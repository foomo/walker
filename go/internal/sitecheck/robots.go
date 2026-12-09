package sitecheck

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/andybalholm/cascadia"
	"github.com/foomo/walker/go/internal/vo"
	"github.com/temoto/robotstxt"
)

const defaultRobotsAgent = "Googlebot"

// Robots is a parsed robots.txt.
type Robots struct {
	data   *robotstxt.RobotsData
	agents map[string]bool
}

// ParseRobots reads the response to a robots.txt request: 2xx is parsed, 4xx
// means no restrictions. Anything else, 5xx included, is an error, so the
// caller can say the file could not be judged instead of blocking everything.
func ParseRobots(status int, body []byte) (*Robots, error) {
	if status >= 500 || status < 200 || status >= 300 && status < 400 {
		return nil, fmt.Errorf("robots.txt answered %d", status)
	}
	data, err := robotstxt.FromStatusAndBytes(status, body)
	if err != nil {
		return nil, err
	}
	return &Robots{data: data, agents: userAgents(body)}, nil
}

// userAgents are the names on the User-agent lines: the parser keeps its groups
// by name but never says which names a file has, and FindGroup falls back to *
func userAgents(body []byte) map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(strings.TrimPrefix(string(body), "\ufeff"), "\n") {
		line, _, _ = strings.Cut(line, "#")
		if field, value, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(field), "user-agent") {
			out[strings.ToLower(strings.TrimSpace(value))] = true
		}
	}
	return out
}

// Allows says whether robots.txt lets agent fetch the url.
func (r *Robots) Allows(agent string, u *url.URL) bool {
	return r.data.FindGroup(agent).Test(u.RequestURI())
}

// Sitemaps are the values of the Sitemap lines.
func (r *Robots) Sitemaps() []string { return r.data.Sitemaps }

// names reports whether the file has a group for exactly this agent, not only
// one that FindGroup would fall back to.
func (r *Robots) names(agent string) bool { return r.agents[strings.ToLower(agent)] }

// IsRobots reports whether t is checked against robots.txt instead of being fetched.
func (t SubresourceTarget) IsRobots() bool {
	return t.rule.Type == "robots"
}

// CheckRobots reports t if robots.txt disallows it for the agent of the rule.
func (t SubresourceTarget) CheckRobots(r *Robots) []vo.CheckFinding {
	if ignored(t.URL, t.rule.Ignore) {
		return nil
	}
	u, err := url.Parse(t.URL)
	if err != nil {
		return nil
	}
	agent := t.rule.robotsAgent()
	if r.Allows(agent, u) {
		return nil
	}
	return t.located([]vo.CheckFinding{t.rule.finding(t.URL, "disallowed for %s by robots.txt", agent)})
}

// RobotsUnavailable is the finding for a robots.txt that could not be read.
func (t SubresourceTarget) RobotsUnavailable(robotsURL string, err error) vo.CheckFinding {
	f := t.rule.finding(robotsURL, "robots.txt could not be read: %v", err)
	f.Source = t.Source
	return f
}

func (rule *Rule) robotsAgent() string {
	if rule.Agent == "" {
		return defaultRobotsAgent
	}
	return rule.Agent
}

func lintRobots(rule *Rule, add func(string, string, ...any)) {
	if len(rule.Select) == 0 {
		add("select", "select is required")
	}
	for _, sel := range rule.Select {
		if _, err := cascadia.Compile(sel); err != nil || strings.TrimSpace(sel) == "" {
			add("select", "invalid selector %q", sel)
		}
	}
	if rule.Sample < 0 {
		add("sample", "sample must not be negative")
	}
	if rule.Attr == "" {
		rule.Attr = "href"
	}
}

// RobotsCache reads the robots.txt of each origin once, for as long as ttl
// (forever if it is 0). A failure is kept as well, so a host that cannot be
// read is not asked again for every page.
type RobotsCache struct {
	fetch   func(robotsURL string) (*Robots, error)
	ttl     time.Duration
	mu      sync.Mutex
	entries map[string]*robotsEntry
}

type robotsEntry struct {
	once   sync.Once
	at     time.Time
	robots *Robots
	err    error
}

func NewRobotsCache(fetch func(robotsURL string) (*Robots, error), ttl time.Duration) *RobotsCache {
	return &RobotsCache{fetch: fetch, ttl: ttl, entries: map[string]*robotsEntry{}}
}

// For is the robots.txt that governs the page url.
func (c *RobotsCache) For(page *url.URL) (*Robots, error) {
	key := page.Scheme + "://" + page.Host + "/robots.txt"
	c.mu.Lock()
	entry := c.entries[key]
	if entry == nil || c.ttl > 0 && !entry.at.IsZero() && time.Since(entry.at) > c.ttl {
		entry = &robotsEntry{}
		c.entries[key] = entry
	}
	c.mu.Unlock()
	entry.once.Do(func() {
		entry.robots, entry.err = c.fetch(key)
		entry.at = time.Now()
	})
	return entry.robots, entry.err
}

func (rule *Rule) fileAgent() string {
	if rule.Agent == "" {
		return "*"
	}
	return rule.Agent
}

func isRobotsTxt(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Path == "/robots.txt"
}

// CheckRobotsFile runs the robots-file rules on a probed robots.txt: the body
// of the final response and the hop that answered it. Other urls are not
// judged, and a rule whose `when` does not match the hop does not run. A status
// outside 2xx is a finding, because a missing file would otherwise pass as
// "nothing to object to", and so is a file the parser rejects.
func (r *Rules) CheckRobotsFile(body []byte, hop vo.Hop) Outcome {
	var out Outcome
	var file *Robots
	var err error
	for i := range r.List {
		rule := &r.List[i]
		if rule.Type != "robots-file" || !r.active(rule) || !isRobotsTxt(hop.URL) || !rule.When.matches(hop) {
			continue
		}
		out.Ran = append(out.Ran, rule.ID)
		if hop.Status < 200 || hop.Status > 299 {
			out.Findings = append(out.Findings, rule.finding(hop.URL, "robots.txt answered %d", hop.Status))
			continue
		}
		if file == nil && err == nil {
			file, err = ParseRobots(hop.Status, body)
		}
		if err != nil {
			out.Findings = append(out.Findings, rule.finding(hop.URL, "robots.txt cannot be parsed: %v", err))
			continue
		}
		out.Findings = append(out.Findings, rule.checkRobotsFile(file, hop.URL)...)
	}
	return out
}

func (rule *Rule) checkRobotsFile(f *Robots, subject string) []vo.CheckFinding {
	var out []vo.CheckFinding
	for _, agent := range rule.RequireAgents {
		if !f.names(agent) {
			out = append(out, rule.finding(subject, "no User-agent: %s group", agent))
		}
	}
	if rule.sitemapRe != nil && !slices.ContainsFunc(f.Sitemaps(), rule.sitemapRe.MatchString) {
		found := "none"
		if len(f.Sitemaps()) > 0 {
			found = strings.Join(f.Sitemaps(), ", ")
		}
		out = append(out, rule.finding(subject, "no Sitemap line matches %s, found %s", rule.RequireSitemap, found))
	}
	for _, s := range f.Sitemaps() {
		if rule.Absolute {
			if u, err := url.Parse(s); err != nil || !u.IsAbs() {
				out = append(out, rule.finding(subject, "Sitemap=%s is not an absolute url", s))
			}
		}
		if rule.forbidRe != nil && rule.forbidRe.MatchString(s) {
			out = append(out, rule.finding(subject, "Sitemap=%s matches the forbidden pattern", s))
		}
	}
	if rule.DenyAll != nil {
		agent := rule.fileAgent()
		switch denied := !f.Allows(agent, &url.URL{Path: "/"}); {
		case *rule.DenyAll && !denied:
			out = append(out, rule.finding(subject, "robots.txt does not disallow / for %s", agent))
		case !*rule.DenyAll && denied:
			out = append(out, rule.finding(subject, "robots.txt disallows / for %s", agent))
		}
	}
	return out
}

func lintRobotsFile(rule *Rule, add func(string, string, ...any)) {
	var err error
	if rule.RequireSitemap != "" {
		if rule.sitemapRe, err = regexp.Compile(rule.RequireSitemap); err != nil {
			add("require-sitemap", "regex: %v", err)
		}
	}
	if rule.ForbidURL != "" {
		if rule.forbidRe, err = regexp.Compile(rule.ForbidURL); err != nil {
			add("forbid-url", "regex: %v", err)
		}
	}
	for _, agent := range rule.RequireAgents {
		if strings.TrimSpace(agent) == "" {
			add("require-agents", "require-agents must not be empty")
			break
		}
	}
	if len(rule.RequireAgents) == 0 && rule.RequireSitemap == "" && rule.ForbidURL == "" && !rule.Absolute && rule.DenyAll == nil {
		add("", "robots-file rule needs one of require-agents, require-sitemap, forbid-url, absolute, deny-all")
	}
}

package sitecheck

import (
	"fmt"
	"net/url"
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
	data *robotstxt.RobotsData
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
	return &Robots{data: data}, nil
}

// Allows says whether robots.txt lets agent fetch the url.
func (r *Robots) Allows(agent string, u *url.URL) bool {
	return r.data.FindGroup(agent).Test(u.RequestURI())
}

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

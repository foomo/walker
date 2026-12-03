package sitecheck

import (
	"fmt"
	"net/url"
	"strings"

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
	if r.data.FindGroup(agent).Test(u.RequestURI()) {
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

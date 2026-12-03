package sitecheck

import (
	"strings"
	"testing"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const robotsRule = `
rules:
  - id: nav-robots
    tags: [navigation]
    type: robots
    select: ['nav a']
`

func robotsTargets(t *testing.T, rules, html string) []SubresourceTarget {
	t.Helper()
	r := mustLoad(t, rules)
	pageURL := mustURL(t, "https://www.example.com/")
	return r.SelectSubresources([]PageRefs{{Page: pageURL.String(), Refs: r.CollectSubresources(page(t, html), pageURL)}})
}

func mustParseRobots(t *testing.T, status int, body string) *Robots {
	t.Helper()
	rb, err := ParseRobots(status, []byte(body))
	require.NoError(t, err)
	return rb
}

func TestParseRobots(t *testing.T) {
	assert.NotNil(t, mustParseRobots(t, 200, "User-agent: *\nDisallow: /private\n"))
	allowAll := mustParseRobots(t, 404, "")
	targets := robotsTargets(t, robotsRule, `<nav><a href="/private/a">x</a></nav>`)
	require.Len(t, targets, 1)
	assert.Empty(t, targets[0].CheckRobots(allowAll), "a missing robots.txt allows everything")
	for _, status := range []int{500, 503, 302} {
		_, err := ParseRobots(status, nil)
		assert.Error(t, err, status)
	}
}

func TestCheckRobots(t *testing.T) {
	const file = "User-agent: *\nDisallow: /private\n\nUser-agent: Googlebot\nDisallow: /g\n"
	targets := robotsTargets(t, robotsRule, `<nav><a href="/private/a?x=1">p</a><a href="/g/a">g</a><a href="/public">o</a><a href="/caf%C3%A9">e</a></nav>`)
	require.True(t, targets[0].IsRobots())
	byURL := map[string][]vo.CheckFinding{}
	rb := mustParseRobots(t, 200, file)
	for _, tg := range targets {
		byURL[tg.URL] = tg.CheckRobots(rb)
	}
	assert.Empty(t, byURL["https://www.example.com/private/a?x=1"], "the Googlebot group replaces the * group")
	require.Len(t, byURL["https://www.example.com/g/a"], 1)
	f := byURL["https://www.example.com/g/a"][0]
	assert.Equal(t, "nav-robots", f.Rule)
	assert.Equal(t, "https://www.example.com/", f.Source)
	assert.Equal(t, []string{"navigation"}, f.Tags)
	assert.Contains(t, f.Message, "Googlebot")
	assert.Empty(t, byURL["https://www.example.com/public"])
}

func TestCheckRobotsOtherAgentAndFallback(t *testing.T) {
	const file = "User-agent: *\nDisallow: /private\n"
	rule := strings.Replace(robotsRule, "select:", "agent: Bingbot\n    select:", 1)
	targets := robotsTargets(t, rule, `<nav><a href="/private/a">p</a></nav>`)
	require.Len(t, targets, 1)
	findings := targets[0].CheckRobots(mustParseRobots(t, 200, file))
	require.Len(t, findings, 1, "no group for the agent, the * group applies")
	assert.Contains(t, findings[0].Message, "Bingbot")
}

func TestCheckRobotsEscapesAndIgnore(t *testing.T) {
	const file = "User-agent: *\nDisallow: /caf%C3%A9\n"
	rule := strings.Replace(robotsRule, "select:", "ignore: ['https://www.example.com/private/keep']\n    select:", 1)
	targets := robotsTargets(t, rule, `<nav><a href="/caf%C3%A9">e</a><a href="/private/keep">k</a></nav>`)
	require.Len(t, targets, 2)
	rb := mustParseRobots(t, 200, file+"Disallow: /private\n")
	var blocked []string
	for _, tg := range targets {
		if len(tg.CheckRobots(rb)) > 0 {
			blocked = append(blocked, tg.URL)
		}
	}
	assert.Equal(t, []string{"https://www.example.com/caf%C3%A9"}, blocked)
}

func TestRobotsUnavailable(t *testing.T) {
	targets := robotsTargets(t, robotsRule, `<nav><a href="/a">a</a></nav>`)
	f := targets[0].RobotsUnavailable("https://www.example.com/robots.txt", assert.AnError)
	assert.Equal(t, "https://www.example.com/robots.txt", f.URL)
	assert.Equal(t, "https://www.example.com/", f.Source)
	assert.Contains(t, f.Message, "robots.txt")
}

func TestCollectRobotsRefs(t *testing.T) {
	targets := robotsTargets(t, strings.Replace(robotsRule, "select:", "sample: 1\n    select:", 1),
		`<nav><a href="/b">b</a><a href="/a">a</a><img src="/i.png"></nav>`)
	require.Len(t, targets, 1)
	assert.Equal(t, "https://www.example.com/a", targets[0].URL)

	both := robotsTargets(t, strings.Replace(robotsRule, "['nav a']", "['nav a', 'nav img']", 1), `<nav><img src="/i.png"></nav>`)
	assert.Empty(t, both, "only href is read by default")
}

func TestLintRobots(t *testing.T) {
	for name, tc := range map[string]struct{ rule, want string }{
		"no select":       {"{id: a, type: robots}", "select is required"},
		"bad selector":    {"{id: a, type: robots, select: ['a[']}", "invalid selector"},
		"negative sample": {"{id: a, type: robots, select: [a], sample: -1}", "sample must not be negative"},
		"check":           {"{id: a, type: robots, select: [a], check: status}", "check is only for subresource rules"},
		"agent elsewhere": {"{id: a, type: status, expect: ['200'], agent: Googlebot}", "agent is only for robots rules"},
	} {
		_, err := Load([]byte("rules:\n  - " + tc.rule + "\n"))
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), tc.want, name)
	}
}

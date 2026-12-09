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

func robotsFileHop(status int) vo.Hop {
	return vo.Hop{URL: "https://www.example.com/robots.txt", Status: status}
}

const robotsFileRules = `
rules:
  - id: robots-content
    tags: [Req-25]
    type: robots-file
    require-agents: ['*']
    require-sitemap: '^https://www\.example\.com/sitemap_index\.xml$'
    forbid-url: '^http://'
    absolute: true
    deny-all: false
`

func TestCheckRobotsFile_Passes(t *testing.T) {
	r := mustLoad(t, robotsFileRules)
	out := r.CheckRobotsFile([]byte("User-agent: *\nDisallow: /cart\nSitemap: https://www.example.com/sitemap_index.xml\nSitemap: https://www.example.com/other.xml\n"), robotsFileHop(200))
	assert.Empty(t, out.Findings)
	assert.Equal(t, []string{"robots-content"}, out.Ran)
	assert.Equal(t, []string{"robots-content"}, out.Passed())
}

func TestCheckRobotsFile_Findings(t *testing.T) {
	r := mustLoad(t, robotsFileRules)
	out := r.CheckRobotsFile([]byte("User-agent: Googlebot\nDisallow: /\nSitemap: /sitemap_index.xml\nSitemap: http://www.example.com/x.xml\n"), robotsFileHop(200))
	assert.Equal(t, []string{
		"no User-agent: * group",
		"no Sitemap line matches ^https://www\\.example\\.com/sitemap_index\\.xml$, found /sitemap_index.xml, http://www.example.com/x.xml",
		"Sitemap=/sitemap_index.xml is not an absolute url",
		"Sitemap=http://www.example.com/x.xml matches the forbidden pattern",
	}, messages(out.Findings))
	for _, f := range out.Findings {
		assert.Equal(t, "robots-content", f.Rule)
		assert.Equal(t, "https://www.example.com/robots.txt", f.URL)
		assert.Equal(t, []string{"Req-25"}, f.Tags)
	}
}

func TestCheckRobotsFile_BlanketDisallow(t *testing.T) {
	r := mustLoad(t, robotsFileRules)
	out := r.CheckRobotsFile([]byte("User-agent: *\nDisallow: /\nSitemap: https://www.example.com/sitemap_index.xml\n"), robotsFileHop(200))
	assert.Equal(t, []string{"robots.txt disallows / for *"}, messages(out.Findings))
}

func TestCheckRobotsFile_DenyAll(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: deny\n    type: robots-file\n    deny-all: true\n")
	assert.Empty(t, r.CheckRobotsFile([]byte("User-agent: *\nDisallow: /\n"), robotsFileHop(200)).Findings)
	out := r.CheckRobotsFile([]byte("User-agent: *\nDisallow: /private\n"), robotsFileHop(200))
	assert.Equal(t, []string{"robots.txt does not disallow / for *"}, messages(out.Findings))
	assert.NotEmpty(t, r.CheckRobotsFile(nil, robotsFileHop(200)).Findings, "an empty file allows everything")
}

func TestCheckRobotsFile_Agent(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: g\n    type: robots-file\n    agent: Googlebot\n    deny-all: false\n")
	file := []byte("User-agent: *\nDisallow:\n\nUser-agent: Googlebot\nDisallow: /\n")
	assert.Equal(t, []string{"robots.txt disallows / for Googlebot"}, messages(r.CheckRobotsFile(file, robotsFileHop(200)).Findings))
}

func TestCheckRobotsFile_Root(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: deny\n    type: robots-file\n    deny-all: true\n")
	for name, file := range map[string]string{
		"disallow /":            "User-agent: *\nDisallow: /\n",
		"wildcard":              "User-agent: *\nDisallow: /*\n",
		"an allow below it":     "User-agent: *\nDisallow: /\nAllow: /public\n",
		"crlf and a bom":        "\xef\xbb\xbfUser-agent: *\r\nDisallow: /\r\n",
		"agent names are blind": "USER-AGENT: *\nDISALLOW: /\n",
	} {
		assert.Empty(t, r.CheckRobotsFile([]byte(file), robotsFileHop(200)).Findings, name)
	}
	for name, file := range map[string]string{
		"a path":    "User-agent: *\nDisallow: /private\n",
		"allow all": "User-agent: *\nDisallow:\n",
	} {
		assert.Len(t, r.CheckRobotsFile([]byte(file), robotsFileHop(200)).Findings, 1, name)
	}
}

func TestCheckRobotsFile_Groups(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: g\n    type: robots-file\n    require-agents: [Googlebot, '*']\n")
	assert.Empty(t, r.CheckRobotsFile([]byte("User-agent: googlebot\nDisallow:\n\nUser-agent: *\nDisallow:\n"), robotsFileHop(200)).Findings)
	out := r.CheckRobotsFile([]byte("User-agent: google\nDisallow:\n"), robotsFileHop(200))
	assert.Equal(t, []string{"no User-agent: Googlebot group", "no User-agent: * group"}, messages(out.Findings), "a shorter name is another group, and the others do not fall back")
}

func TestCheckRobotsFile_ParseError(t *testing.T) {
	r := mustLoad(t, robotsFileRules)
	out := r.CheckRobotsFile([]byte("Disallow: /x\nUser-agent: *\n"), robotsFileHop(200))
	require.Len(t, out.Findings, 1)
	assert.Contains(t, out.Findings[0].Message, "robots.txt cannot be parsed")
	assert.Equal(t, []string{"robots-content"}, out.Ran)
}

func TestCheckRobotsFile_Status(t *testing.T) {
	r := mustLoad(t, robotsFileRules)
	for _, status := range []int{404, 500} {
		out := r.CheckRobotsFile([]byte("User-agent: *\n"), robotsFileHop(status))
		assert.Len(t, out.Findings, 1, status)
		assert.Contains(t, out.Findings[0].Message, "robots.txt answered")
		assert.Equal(t, []string{"robots-content"}, out.Ran)
	}
}

func TestCheckRobotsFile_When(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: prod\n    type: robots-file\n    deny-all: false\n    when: {host: 'www.*'}\n  - id: stage\n    type: robots-file\n    deny-all: true\n    when: {host: 'stage.*'}\n")
	hop := vo.Hop{URL: "https://stage.example.com/robots.txt", Status: 200}
	out := r.CheckRobotsFile([]byte("User-agent: *\nDisallow: /\n"), hop)
	assert.Equal(t, []string{"stage"}, out.Ran)
	assert.Empty(t, out.Findings)
}

func TestCheckRobotsFile_OnlyRobotsTxt(t *testing.T) {
	r := mustLoad(t, robotsFileRules)
	out := r.CheckRobotsFile([]byte("<urlset/>"), vo.Hop{URL: "https://www.example.com/sitemap_index.xml", Status: 200})
	assert.Empty(t, out.Ran)
	assert.Empty(t, out.Findings)
}

func TestCheckRobotsFile_DisabledRule(t *testing.T) {
	r := mustLoad(t, "decisions: {off: true}\nrules:\n  - id: x\n    type: robots-file\n    deny-all: true\n    disabled-if: off\n")
	assert.Empty(t, r.CheckRobotsFile(nil, robotsFileHop(200)).Ran)
}

func TestLintRobotsFile(t *testing.T) {
	for name, tc := range map[string]struct{ rule, want string }{
		"nothing to check":    {"type: robots-file", "needs one of"},
		"bad sitemap regex":   {"type: robots-file\n    require-sitemap: '('", "line 4: regex"},
		"bad forbid regex":    {"type: robots-file\n    forbid-url: '('", "line 4: regex"},
		"require-url":         {"type: robots-file\n    require-url: 'x'", "only for reference and sitemap"},
		"sitemap on a header": {"type: header\n    name: X\n    count: 1\n    require-sitemap: 'x'", "only for robots-file"},
		"agents on a header":  {"type: header\n    name: X\n    count: 1\n    require-agents: ['*']", "only for robots-file"},
		"deny-all on a page":  {"type: status\n    expect: ['200']\n    deny-all: true", "only for robots-file"},
		"empty agent":         {"type: robots-file\n    require-agents: ['']", "require-agents"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte("rules:\n  - id: r\n    " + tc.rule + "\n"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

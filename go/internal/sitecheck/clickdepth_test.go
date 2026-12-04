package sitecheck

import (
	"net/url"
	"testing"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const depthRule = `{id: depth, type: click-depth, max: 2, match: '^https://x/c/'}`

func depthPage(page string, linked ...string) PageLinks {
	return PageLinks{Page: page, Sets: []vo.LinkSet{{Rule: "depth", URLs: linked}}}
}

func depthOutcome(t *testing.T, rule string, starts []string, pages ...PageLinks) map[string]Outcome {
	t.Helper()
	return mustLoad(t, "rules:\n  - "+rule+"\n").CheckClickDepth(pages, starts)
}

func TestClickDepthPasses(t *testing.T) {
	got := depthOutcome(t, depthRule, []string{"https://x/"},
		depthPage("https://x/", "https://x/c/a"),
		depthPage("https://x/c/a", "https://x/c/a/b"),
		depthPage("https://x/c/a/b"))
	assert.Equal(t, []string{"depth"}, got["https://x/c/a"].Ran)
	assert.Equal(t, []string{"depth"}, got["https://x/c/a/b"].Ran)
	assert.Empty(t, got["https://x/"].Ran, "the start page does not match")
	for page, o := range got {
		assert.Empty(t, o.Findings, page)
	}
}

func TestClickDepthTooDeep(t *testing.T) {
	got := depthOutcome(t, depthRule, []string{"https://x/"},
		depthPage("https://x/", "https://x/c/1"),
		depthPage("https://x/c/1", "https://x/c/2"),
		depthPage("https://x/c/2", "https://x/c/3"),
		depthPage("https://x/c/3"))
	require.Len(t, got["https://x/c/3"].Findings, 1)
	assert.Equal(t, "3 clicks from the start, at most 2", got["https://x/c/3"].Findings[0].Message)
	assert.Equal(t, "https://x/c/3", got["https://x/c/3"].Findings[0].URL)
	assert.Empty(t, got["https://x/c/2"].Findings)
}

func TestClickDepthShortestPath(t *testing.T) {
	got := depthOutcome(t, depthRule, []string{"https://x/"},
		depthPage("https://x/", "https://x/c/a", "https://x/c/z"),
		depthPage("https://x/c/a", "https://x/c/b"),
		depthPage("https://x/c/b", "https://x/c/c"),
		depthPage("https://x/c/c", "https://x/c/y"),
		depthPage("https://x/c/y", "https://x/c/w"),
		depthPage("https://x/c/z", "https://x/c/w"),
		depthPage("https://x/c/w"))
	assert.Empty(t, got["https://x/c/w"].Findings, "w is two clicks away through z, however many through the long chain")
}

func TestClickDepthUnreachable(t *testing.T) {
	got := depthOutcome(t, depthRule, []string{"https://x/"},
		depthPage("https://x/", "https://x/c/a"),
		depthPage("https://x/c/a"),
		depthPage("https://x/c/island"))
	require.Len(t, got["https://x/c/island"].Findings, 1)
	assert.Equal(t, "not reachable from the start pages by a[href]", got["https://x/c/island"].Findings[0].Message)
}

func TestClickDepthIgnoresPagesOutsideTheRun(t *testing.T) {
	got := depthOutcome(t, depthRule, []string{"https://x/"},
		depthPage("https://x/", "https://x/c/gone"),
		depthPage("https://x/c/after", "https://x/c/after2"),
		depthPage("https://x/c/after2"))
	assert.NotContains(t, got, "https://x/c/gone")
	assert.Len(t, got["https://x/c/after"].Findings, 1, "only linked from a page that is not part of the run")
}

func TestClickDepthCycles(t *testing.T) {
	got := depthOutcome(t, depthRule, []string{"https://x/"},
		depthPage("https://x/", "https://x/", "https://x/c/a"),
		depthPage("https://x/c/a", "https://x/", "https://x/c/a"))
	for page, o := range got {
		assert.Empty(t, o.Findings, page)
	}
}

func TestClickDepthNeedsStarts(t *testing.T) {
	got := depthOutcome(t, depthRule, nil,
		depthPage("https://x/c/b"),
		depthPage("https://x/c/a"))
	require.Len(t, got["https://x/c/a"].Findings, 1)
	assert.Contains(t, got["https://x/c/a"].Findings[0].Message, "click-depth needs a crawl")
	assert.Equal(t, []string{"depth"}, got["https://x/c/a"].Ran)
	assert.Empty(t, got["https://x/c/b"].Findings)
}

func TestClickDepthMatchDefault(t *testing.T) {
	got := depthOutcome(t, `{id: depth, type: click-depth, max: 0}`, []string{"https://x/"},
		depthPage("https://x/", "https://x/a"),
		depthPage("https://x/a"))
	assert.Equal(t, []string{"depth"}, got["https://x/"].Ran)
	assert.Len(t, got["https://x/a"].Findings, 1)
}

func TestLintClickDepth(t *testing.T) {
	for name, tc := range map[string]struct{ rule, want string }{
		"no max":       {"{id: a, type: click-depth}", "max is required"},
		"negative":     {"{id: a, type: click-depth, max: -1}", "max must not be negative"},
		"bad match":    {"{id: a, type: click-depth, max: 1, match: '('}", "regex"},
		"bad selector": {"{id: a, type: click-depth, max: 1, select: ['a[']}", "invalid selector"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte("rules:\n  - " + tc.rule + "\n"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
	_, err := Load([]byte("rules:\n  - {id: a, type: click-depth, max: 0}\n"))
	assert.NoError(t, err)
}

func TestCollectLinkSetsForClickDepth(t *testing.T) {
	r := mustLoad(t, `
rules:
  - {id: depth, type: click-depth, max: 3}
  - {id: parent, type: linked-from, match: '^https://x/c/'}
`)
	pageURL, _ := url.Parse("https://x/")
	doc := parseDoc(t, `<body><a href="/c/b"></a><a href="/c/a"></a><a href="/c/a"></a><noscript><a href="/c/n"></a></noscript></body>`)
	got := r.CollectLinkSets(doc, pageURL)
	assert.Equal(t, []vo.LinkSet{
		{Rule: "depth", URLs: []string{"https://x/c/a", "https://x/c/b"}},
		{Rule: "parent", URLs: []string{"https://x/c/a", "https://x/c/b"}},
	}, got)
}

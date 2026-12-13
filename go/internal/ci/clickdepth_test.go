package ci

import (
	"testing"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func depthResult(url string, start bool, linked ...string) PageResult {
	return PageResult{URL: url, State: StateChecked, Start: start, Status: 200, LinkSets: []vo.LinkSet{{Rule: "depth", URLs: linked}}}
}

func depthRules(t *testing.T) *sitecheck.Rules {
	t.Helper()
	r, err := sitecheck.Load([]byte("rules:\n  - {id: depth, type: click-depth, max: 1, match: '^https://x/c/'}\n"))
	require.NoError(t, err)
	return r
}

func TestCheckAcrossPagesClickDepth(t *testing.T) {
	results := []PageResult{
		depthResult("https://x/", true, "https://x/c/a"),
		depthResult("https://x/c/a", false, "https://x/c/b"),
		depthResult("https://x/c/b", false),
	}
	newSession(ValidateOptions{Checks: depthRules(t)}).checkAcrossPages(t.Context(), results)
	assert.Empty(t, results[1].Checks)
	require.Len(t, results[2].Checks, 1)
	assert.Equal(t, "2 clicks from the start, at most 1", results[2].Checks[0].Message)
	assert.Contains(t, results[2].Ran, "depth")
	assert.Contains(t, results[1].Ran, "depth")
}

func TestCheckAcrossPagesClickDepthWithoutStarts(t *testing.T) {
	results := []PageResult{
		depthResult("https://x/c/b", false),
		depthResult("https://x/c/a", false),
	}
	newSession(ValidateOptions{Checks: depthRules(t)}).checkAcrossPages(t.Context(), results)
	require.Len(t, results[1].Checks, 1, "the first page in sorted order")
	assert.Contains(t, results[1].Checks[0].Message, "needs a crawl")
	assert.Empty(t, results[0].Checks)
}

func TestFromStatusMarksStarts(t *testing.T) {
	st := vo.Status{Results: map[string]vo.ScrapeResult{
		"https://x/":    {TargetURL: "https://x/", Code: 200, ContentType: "text/html"},
		"https://x/c/a": {TargetURL: "https://x/c/a", Code: 200, ContentType: "text/html"},
	}}
	got := FromStatus(st, []string{"https://x/"})
	byURL := map[string]PageResult{}
	for _, r := range got {
		byURL[r.URL] = r
	}
	assert.True(t, byURL["https://x/"].Start)
	assert.False(t, byURL["https://x/c/a"].Start)
}

func TestCheckAcrossPagesClickDepthThroughSkippedPages(t *testing.T) {
	hub := depthResult("https://x/hub", false, "https://x/c/a")
	hub.State, hub.Status, hub.Reason = StateSkipped, 200, "no shape for group default"
	results := []PageResult{
		depthResult("https://x/", true, "https://x/hub"),
		hub,
		depthResult("https://x/c/a", false),
	}
	rules, err := sitecheck.Load([]byte("rules:\n  - {id: depth, type: click-depth, max: 2, match: '^https://x/c/'}\n"))
	require.NoError(t, err)
	newSession(ValidateOptions{Checks: rules}).checkAcrossPages(t.Context(), results)
	assert.Empty(t, results[2].Checks, "a page that loaded is part of the run, whatever the shapes say")
	assert.Contains(t, results[2].Ran, "depth")
}

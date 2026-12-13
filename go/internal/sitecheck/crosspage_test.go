package sitecheck

import (
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const crossRules = `
rules:
  - id: image-url-same-across-languages
    tags: [req-10, Req-64.8]
    type: cross-page
    group-by: '^(?:/(?:fr|it))?(/p/\d+)$'
    select: "main img"
    attr: src
    expect: same
`

func TestLintCrossPage(t *testing.T) {
	for name, tc := range map[string]struct{ rule, want string }{
		"no group-by":  {"{id: a, type: cross-page, select: img, attr: src}", "group-by is required"},
		"bad regex":    {"{id: a, type: cross-page, group-by: '(', select: img, attr: src}", "regex"},
		"no capture":   {"{id: a, type: cross-page, group-by: '^/p/', select: img, attr: src}", "capture group"},
		"no select":    {"{id: a, type: cross-page, group-by: '(x)', attr: src}", "select is required"},
		"no attr":      {"{id: a, type: cross-page, group-by: '(x)', select: img}", "attr is required"},
		"other mode":   {"{id: a, type: cross-page, group-by: '(x)', select: img, attr: src, expect: differs}", "expect is same"},
		"bad selector": {"{id: a, type: cross-page, group-by: '(x)', select: 'img[', attr: src}", "invalid selector"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte("rules:\n  - " + tc.rule + "\n"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
	_, err := Load([]byte(crossRules))
	require.NoError(t, err)
	_, err = Load([]byte("rules:\n  - {id: a, type: cross-page, group-by: '(x)', select: img, attr: src}\n"))
	assert.NoError(t, err, "expect defaults to same")
}

func TestCollectCrossPageValues(t *testing.T) {
	r := mustLoad(t, crossRules)
	doc := page(t, `<main><img src="/i/b"><img src="/i/a"><img src="/i/a"><img></main><img src="/outside">`)
	target := func(s string) *url.URL { u, _ := url.Parse(s); return u }

	got := r.CollectCrossPage(doc, target("https://x/fr/p/123?x=1"))
	assert.Equal(t, []vo.CrossPageValue{{Rule: "image-url-same-across-languages", Entity: "/p/123", Values: []string{"/i/a", "/i/b"}}}, got)
	assert.Empty(t, r.CollectCrossPage(doc, target("https://x/de/p/123")), "only paths that match take part")
	assert.Empty(t, r.CollectCrossPage(doc, target("https://x/p/abc")))
}

func values(rule, entity string, v ...string) []vo.CrossPageValue {
	return []vo.CrossPageValue{{Rule: rule, Entity: entity, Values: v}}
}

func TestCheckCrossPage(t *testing.T) {
	r := mustLoad(t, crossRules)
	const id = "image-url-same-across-languages"

	equal := r.CheckCrossPage([]PageValues{
		{Page: "https://x/p/1", Values: values(id, "/p/1", "a", "b")},
		{Page: "https://x/fr/p/1", Values: values(id, "/p/1", "a", "b")},
		{Page: "https://x/it/p/1", Values: values(id, "/p/1", "a", "b")},
	})
	for page, outcome := range equal {
		assert.Empty(t, outcome.Findings, page)
		assert.Equal(t, []string{id}, outcome.Ran, page)
	}
	assert.Len(t, equal, 3)

	differs := r.CheckCrossPage([]PageValues{
		{Page: "https://x/p/1", Values: values(id, "/p/1", "a", "b")},
		{Page: "https://x/fr/p/1", Values: values(id, "/p/1", "a", "b", "c")},
		{Page: "https://x/it/p/1", Values: values(id, "/p/1", "a", "b")},
	})
	assert.Empty(t, differs["https://x/p/1"].Findings)
	assert.Empty(t, differs["https://x/it/p/1"].Findings)
	findings := differs["https://x/fr/p/1"].Findings
	require.Len(t, findings, 1)
	assert.Equal(t, id, findings[0].Rule)
	assert.Equal(t, []string{"req-10", "Req-64.8"}, findings[0].Tags)
	assert.Equal(t, "https://x/fr/p/1", findings[0].URL)
	for _, want := range []string{"/p/1", "https://x/p/1", "https://x/it/p/1", "extra [c]"} {
		assert.Contains(t, findings[0].Message, want)
	}

	different := r.CheckCrossPage([]PageValues{
		{Page: "https://x/p/1", Values: values(id, "/p/1", "a")},
		{Page: "https://x/fr/p/1", Values: values(id, "/p/1", "b")},
	})
	assert.Empty(t, different["https://x/fr/p/1"].Findings, "on a tie the first page in sorted order is the reference")
	require.Len(t, different["https://x/p/1"].Findings, 1)
	assert.Contains(t, different["https://x/p/1"].Findings[0].Message, "extra [a], missing [b]")
}

func TestCheckCrossPageSkipsGroupsOfOnePage(t *testing.T) {
	r := mustLoad(t, crossRules)
	const id = "image-url-same-across-languages"
	got := r.CheckCrossPage([]PageValues{
		{Page: "https://x/p/1", Values: values(id, "/p/1", "a")},
		{Page: "https://x/p/2", Values: values(id, "/p/2", "b")},
	})
	assert.Empty(t, got, "no group has two pages, the rule did not run")
}

const strippedRules = `
rules:
  - id: nav-same
    type: cross-page
    group-by: '^/(?:de|fr|it)(/.*)?$'
    select: ["nav a"]
    attr: href
    strip: ['^/(?:de|fr|it)']
`

func TestCollectCrossPageStrip(t *testing.T) {
	r := mustLoad(t, strippedRules)
	doc := page(t, `<nav><a href="/de/herren"></a><a href="/de/damen"></a><a href="/de/herren"></a></nav>`)
	target := func(s string) *url.URL { u, _ := url.Parse(s); return u }

	got := r.CollectCrossPage(doc, target("https://x/de"))
	assert.Equal(t, []vo.CrossPageValue{{Rule: "nav-same", Entity: "", Values: []string{"/damen", "/herren"}}}, got)
	got = r.CollectCrossPage(doc, target("https://x/fr/p/1"))
	require.Len(t, got, 1)
	assert.Equal(t, "/p/1", got[0].Entity)
}

func TestCollectCrossPageStripKeepsEmptyAndCollapses(t *testing.T) {
	r := mustLoad(t, strippedRules)
	doc := page(t, `<nav><a href="/de"></a><a href="/de/a"></a><a href="/fr/a"></a></nav>`)
	u, _ := url.Parse("https://x/de")
	got := r.CollectCrossPage(doc, u)
	require.Len(t, got, 1)
	assert.Equal(t, []string{"", "/a"}, got[0].Values)
}

func TestCheckCrossPageStripped(t *testing.T) {
	r := mustLoad(t, strippedRules)
	got := r.CheckCrossPage([]PageValues{
		{Page: "https://x/de", Values: values("nav-same", "", "/damen", "/herren")},
		{Page: "https://x/fr", Values: values("nav-same", "", "/damen", "/herren")},
		{Page: "https://x/it", Values: values("nav-same", "", "/damen")},
	})
	assert.Empty(t, got["https://x/de"].Findings)
	assert.Empty(t, got["https://x/fr"].Findings)
	require.Len(t, got["https://x/it"].Findings, 1)
	assert.Contains(t, got["https://x/it"].Findings[0].Message, "missing [/herren]")
}

func TestCheckCrossPageCompareCount(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: nav-count
    type: cross-page
    group-by: '^/(?:de|fr|it)(/.*)?$'
    select: ["nav a"]
    attr: href
    compare: count
`)
	got := r.CheckCrossPage([]PageValues{
		{Page: "https://x/de", Values: values("nav-count", "", "/herren", "/damen")},
		{Page: "https://x/fr", Values: values("nav-count", "", "/hommes", "/femmes")},
		{Page: "https://x/it", Values: values("nav-count", "", "/uomo", "/donna", "/bimbi")},
	})
	assert.Empty(t, got["https://x/de"].Findings)
	assert.Empty(t, got["https://x/fr"].Findings)
	require.Len(t, got["https://x/it"].Findings, 1)
	msg := got["https://x/it"].Findings[0].Message
	for _, want := range []string{"3 values", "2 on", "https://x/de", "https://x/fr"} {
		assert.Contains(t, msg, want)
	}
}

func TestLintCrossPageStripCompare(t *testing.T) {
	base := "{id: a, type: cross-page, group-by: '(x)', select: img, attr: src"
	for name, tc := range map[string]struct{ rule, want string }{
		"bad strip":       {base + ", strip: ['(']}", "strip"},
		"unknown compare": {base + ", compare: set}", "compare is values or count"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte("rules:\n  - " + tc.rule + "\n"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
	for _, ok := range []string{base + ", compare: values}", base + ", compare: count}", base + ", strip: ['^/fr']}"} {
		_, err := Load([]byte("rules:\n  - " + ok + "\n"))
		assert.NoError(t, err, ok)
	}
}

func TestCheckCrossPageManyPagesOfOneEntity(t *testing.T) {
	r := mustLoad(t, crossRules)
	const id = "image-url-same-across-languages"
	same := make([]string, 20)
	for i := range same {
		same[i] = fmt.Sprintf("/i/%02d", i)
	}
	pages := make([]PageValues, 15000)
	for i := range pages {
		pages[i] = PageValues{Page: fmt.Sprintf("https://x/p/%05d", i), Values: values(id, "/p/1", same...)}
	}
	start := time.Now()
	got := r.CheckCrossPage(pages)
	assert.Len(t, got, len(pages))
	assert.Less(t, time.Since(start), 3*time.Second)
}

func TestStructureExampleStripKeepsUnprefixedPaths(t *testing.T) {
	r, err := LoadFile("../../../docs/structure.checks.yaml")
	require.NoError(t, err)
	doc := page(t, `<nav><a href="/de/herren"></a><a href="https://www.example.com/fr/herren"></a><a href="/deals"></a><a href="/items"></a></nav>`)
	u, _ := url.Parse("https://www.example.com/de")
	for _, v := range r.CollectCrossPage(doc, u) {
		if v.Rule == "nav-links-same-across-languages" {
			assert.Equal(t, []string{"/deals", "/herren", "/items"}, v.Values)
			return
		}
	}
	t.Fatal("rule did not collect")
}

package sitecheck

import (
	"net/url"
	"testing"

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
	assert.NoError(t, err)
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

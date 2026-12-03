package sitecheck

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const canonicalRules = `
rules:
  - id: nav-canonical
    tags: [navigation]
    type: subresource
    select: ['nav a']
    attr: href
    check: canonical
  - id: nav-status
    type: subresource
    select: ['nav a']
    attr: href
    check: status
    expect: ['200']
`

func canonicalTarget(t *testing.T, rules, requested string) SubresourceTarget {
	t.Helper()
	r := mustLoad(t, rules)
	targets := r.SelectSubresources([]PageRefs{{Page: "https://www.example.com/", Refs: nil}})
	require.Empty(t, targets)
	pageURL := mustURL(t, "https://www.example.com/")
	doc := page(t, `<nav><a href="`+requested+`">x</a></nav>`)
	targets = r.SelectSubresources([]PageRefs{{Page: pageURL.String(), Refs: r.CollectSubresources(doc, pageURL)}})
	require.NotEmpty(t, targets)
	return targets[0]
}

func TestCheckCanonical(t *testing.T) {
	const requested = "https://www.example.com/de/damen"
	tg := canonicalTarget(t, canonicalRules, "/de/damen")
	require.Equal(t, "nav-canonical", tg.Rule)
	require.Equal(t, requested, tg.URL)

	for name, tc := range map[string]struct {
		ev   string
		body string
		want string
	}{
		"absolute self":    {htmlType, `<link rel="canonical" href="https://www.example.com/de/damen">`, ""},
		"relative self":    {htmlType, `<link rel="canonical" href="/de/damen">`, ""},
		"fragment":         {htmlType, `<link rel="canonical" href="/de/damen#top">`, ""},
		"elsewhere":        {htmlType, `<link rel="canonical" href="/de/herren">`, "canonical link points to https://www.example.com/de/herren, want https://www.example.com/de/damen"},
		"trailing slash":   {htmlType, `<link rel="canonical" href="/de/damen/">`, "canonical link points to https://www.example.com/de/damen/"},
		"query":            {htmlType, `<link rel="canonical" href="/de/damen?p=2">`, "canonical link points to https://www.example.com/de/damen?p=2"},
		"missing":          {htmlType, `<p>none</p>`, "no canonical link"},
		"empty href":       {htmlType, `<link rel="canonical" href="">`, "no canonical link"},
		"first one counts": {htmlType, `<link rel="canonical" href="/de/damen"><link rel="canonical" href="/x">`, ""},
		"not html":         {"Content-Type: application/pdf", `%PDF`, ""},
		"no content type":  {"", `<p>none</p>`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			h := hop(requested, 200)
			if tc.ev != "" {
				h = hop(requested, 200, tc.ev)
			}
			findings := tg.CheckSubresource(evidence(h), []byte(tc.body))
			if tc.want == "" {
				assert.Empty(t, findings)
				return
			}
			require.Len(t, findings, 1)
			assert.Contains(t, findings[0].Message, tc.want)
			assert.Equal(t, requested, findings[0].URL)
			assert.Equal(t, "https://www.example.com/", findings[0].Source)
			assert.Equal(t, []string{"navigation"}, findings[0].Tags)
		})
	}

	t.Run("not found gives no canonical finding", func(t *testing.T) {
		assert.Empty(t, tg.CheckSubresource(evidence(hop(requested, 404, htmlType)), []byte(`<p>none</p>`)))
	})

	t.Run("a redirect", func(t *testing.T) {
		ev := evidence(hop(requested, 301), hop("https://www.example.com/de/damen-neu", 200, htmlType))
		findings := tg.CheckSubresource(ev, []byte(`<link rel="canonical" href="/de/damen-neu">`))
		require.Len(t, findings, 1)
		assert.Contains(t, findings[0].Message, "canonical link points to https://www.example.com/de/damen-neu")
	})
}

func TestNeedsBodyAndHeaderNames(t *testing.T) {
	r := mustLoad(t, canonicalRules)
	pageURL := mustURL(t, "https://www.example.com/")
	doc := page(t, `<nav><a href="/de/damen">x</a></nav>`)
	targets := r.SelectSubresources([]PageRefs{{Page: pageURL.String(), Refs: r.CollectSubresources(doc, pageURL)}})
	require.Len(t, targets, 2)
	assert.True(t, targets[0].NeedsBody())
	assert.False(t, targets[1].NeedsBody())
	assert.Equal(t, []string{"Content-Type"}, r.HeaderNames())
}

func TestCanonicalSubresourceLint(t *testing.T) {
	_, err := Load([]byte("rules:\n  - {id: a, type: subresource, select: [a], attr: href, check: canonical}\n"))
	assert.NoError(t, err)
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	require.NoError(t, err)
	return u
}

func TestCheckCanonicalHonorsWhen(t *testing.T) {
	rules := `
ownhosts: ["example.com", "*.example.com"]
rules:
  - id: nav-canonical
    type: subresource
    select: ['nav a']
    attr: href
    check: canonical
    when: {own: true}
`
	r := mustLoad(t, rules)
	pageURL := mustURL(t, "https://www.example.com/")
	doc := page(t, `<nav><a href="https://social.test/x">s</a><a href="/de/damen">d</a></nav>`)
	targets := r.SelectSubresources([]PageRefs{{Page: pageURL.String(), Refs: r.CollectSubresources(doc, pageURL)}})
	require.Len(t, targets, 2)
	for _, tg := range targets {
		findings := tg.CheckSubresource(evidence(hop(tg.URL, 200, htmlType)), []byte(`<p>none</p>`))
		if tg.URL == "https://social.test/x" {
			assert.Empty(t, findings, "a third party is out of scope")
		} else {
			assert.Len(t, findings, 1)
		}
	}
}

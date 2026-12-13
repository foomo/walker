package sitecheck

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const altSources = `sources:
      - {select: 'link[rel=alternate][hreflang]', attr: href}`

func altLinks(alternates ...string) string {
	var b strings.Builder
	for _, a := range alternates {
		code, href, _ := strings.Cut(a, "=")
		fmt.Fprintf(&b, `<link rel="alternate" hreflang="%s" href="%s">`, code, href)
	}
	return b.String()
}

func altHTML(alternates ...string) string {
	return "<html><head>" + altLinks(alternates...) + "</head></html>"
}

func collectRefs(t *testing.T, r *Rules, page, html string) PageRefSets {
	t.Helper()
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	require.NoError(t, err)
	u, err := url.Parse(page)
	require.NoError(t, err)
	return PageRefSets{Page: page, Sets: r.CollectRefs(doc, u)}
}

func TestCollectRefs(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: alt
    type: reciprocal
    key: hreflang
    key-regex: '^([a-z]{2})-'
    `+altSources+`
`)
	p := collectRefs(t, r, "https://www.example.com/de/a", altHTML(
		"de-CH=/de/a#top", "fr-CH=https://www.example.com/fr/a", "fr-CH=https://www.example.com/fr/a",
		"it-CH=mailto:x@example.com", "x-default=/de/a"))
	require.Len(t, p.Sets, 1)
	assert.Equal(t, "alt", p.Sets[0].Rule)
	assert.Equal(t, []vo.Ref{
		{Key: "de", URL: "https://www.example.com/de/a"},
		{Key: "fr", URL: "https://www.example.com/fr/a"},
	}, p.Sets[0].Refs, "relative urls resolve, fragments go, duplicates collapse, values without a key match and non-http urls are dropped")
}

func TestCollectRefs_WhenURLSelectsPages(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: alt
    type: reciprocal
    when: {url: '/de/'}
    `+altSources+`
`)
	assert.Empty(t, collectRefs(t, r, "https://www.example.com/fr/a", altHTML("fr=/fr/a")).Sets)
	assert.Len(t, collectRefs(t, r, "https://www.example.com/de/a", altHTML("de=/de/a")).Sets, 1)
}

func refsOf(t *testing.T, r *Rules, pages map[string]string) []PageRefSets {
	t.Helper()
	out := make([]PageRefSets, 0, len(pages))
	for page, html := range pages {
		out = append(out, collectRefs(t, r, page, html))
	}
	return out
}

const reciprocalRules = `
rules:
  - id: back
    type: reciprocal
    key: hreflang
    ` + altSources + `
`

func TestReciprocal_CompleteSetPasses(t *testing.T) {
	r := mustLoad(t, reciprocalRules)
	all := []string{"de-CH=https://x.test/de/a", "fr-CH=https://x.test/fr/a", "x-default=https://x.test/de/a"}
	out := r.CheckReciprocal(refsOf(t, r, map[string]string{
		"https://x.test/de/a": altHTML(all...),
		"https://x.test/fr/a": altHTML(all...),
	}))
	for _, page := range []string{"https://x.test/de/a", "https://x.test/fr/a"} {
		assert.Empty(t, out[page].Findings, page)
		assert.Equal(t, []string{"back"}, out[page].Ran, page)
	}
}

func TestReciprocal_MissingReturnReferenceIsOnThePageThatLacksIt(t *testing.T) {
	r := mustLoad(t, reciprocalRules)
	out := r.CheckReciprocal(refsOf(t, r, map[string]string{
		"https://x.test/de/a": altHTML("de-CH=https://x.test/de/a", "fr-CH=https://x.test/fr/a"),
		"https://x.test/fr/a": altHTML("fr-CH=https://x.test/fr/a"),
	}))
	assert.Empty(t, out["https://x.test/de/a"].Findings)
	require.Len(t, out["https://x.test/fr/a"].Findings, 1)
	assert.Equal(t, "https://x.test/de/a references it as fr-CH, it does not reference https://x.test/de/a back", out["https://x.test/fr/a"].Findings[0].Message)
	assert.Equal(t, []string{"back"}, out["https://x.test/fr/a"].Ran, "a rule that ran is listed once")
	assert.Equal(t, "back", out["https://x.test/fr/a"].Findings[0].Rule)
}

func TestReciprocal_ReturnKeyHasToBeTheKeyOfThePageItself(t *testing.T) {
	r := mustLoad(t, reciprocalRules)
	out := r.CheckReciprocal(refsOf(t, r, map[string]string{
		"https://x.test/de/a": altHTML("de-CH=https://x.test/de/a", "fr-CH=https://x.test/fr/a"),
		"https://x.test/fr/a": altHTML("fr-CH=https://x.test/fr/a", "de-DE=https://x.test/de/a"),
	}))
	require.Len(t, out["https://x.test/fr/a"].Findings, 1)
	assert.Equal(t, "https://x.test/de/a calls itself de-CH, it names it de-DE", out["https://x.test/fr/a"].Findings[0].Message)
}

func TestReciprocal_PageOutsideTheRunIsTheReferrersFinding(t *testing.T) {
	r := mustLoad(t, reciprocalRules)
	pages := map[string]string{"https://x.test/de/a": altHTML("de-CH=https://x.test/de/a", "fr-CH=https://x.test/fr/a")}
	out := r.CheckReciprocal(refsOf(t, r, pages))
	require.Len(t, out["https://x.test/de/a"].Findings, 1)
	assert.Equal(t, "references https://x.test/fr/a, which is not a page of the run, so its return reference cannot be checked", out["https://x.test/de/a"].Findings[0].Message)

	r = mustLoad(t, strings.Replace(reciprocalRules, "    key: hreflang", "    key: hreflang\n    optional: true", 1))
	out = r.CheckReciprocal(refsOf(t, r, pages))
	assert.Empty(t, out["https://x.test/de/a"].Findings, "optional lets a page outside the run pass")
}

func TestReciprocal_WithoutKeyOnlyTheUrlsCount(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: amp\n    type: reciprocal\n    sources:\n      - {select: 'link[rel=amphtml]', attr: href}\n      - {select: 'link[rel=canonical]', attr: href}\n")
	out := r.CheckReciprocal(refsOf(t, r, map[string]string{
		"https://x.test/a":     `<link rel="canonical" href="https://x.test/a"><link rel="amphtml" href="https://x.test/amp/a">`,
		"https://x.test/amp/a": `<link rel="canonical" href="https://x.test/a">`,
	}))
	assert.Empty(t, out["https://x.test/a"].Findings)
	assert.Empty(t, out["https://x.test/amp/a"].Findings)
}

func TestRefRulesLint(t *testing.T) {
	for name, tc := range map[string]struct{ rule, want string }{
		"no sources":              {"{id: a, type: reciprocal}", "sources is required"},
		"jsonld source":           {"{id: a, type: reciprocal, sources: [{select: a, jsonld: [url]}]}", "attr"},
		"key-regex without key":   {"{id: a, type: reciprocal, key-regex: '^(x)', sources: [{select: a, attr: href}]}", "key-regex needs key"},
		"bad key-regex":           {"{id: a, type: reciprocal, key: k, key-regex: '(', sources: [{select: a, attr: href}]}", "regex:"},
		"sitemaps on reciprocal":  {"{id: a, type: reciprocal, sitemaps: x, sources: [{select: a, attr: href}]}", "sitemaps is only for"},
		"bad sitemaps":            {"{id: a, type: sitemap-coverage, sitemaps: '(', sources: [{select: a, attr: href}]}", "sitemaps regex"},
		"placeholder without key": {"{id: a, type: sitemap-coverage, sitemaps: 'x-{key}', sources: [{select: a, attr: href}]}", "{key} needs key"},
		"bad expect":              {"{id: a, type: sitemap-coverage, expect: [nope], sources: [{select: a, attr: href}]}", "expect"},
		"key on another type":     {"{id: a, type: count, select: [a], min: 1, key: k}", "key and key-regex are only for"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte("rules:\n  - " + tc.rule + "\n"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestReciprocal_SelfNamesThePageItself(t *testing.T) {
	r := mustLoad(t, strings.Replace(reciprocalRules, "    key: hreflang", "    key: hreflang\n    self: true", 1))
	out := r.CheckReciprocal(refsOf(t, r, map[string]string{
		"https://x.test/de/a": altHTML("de-CH=https://x.test/de/a", "fr-CH=https://x.test/fr/a"),
		"https://x.test/fr/a": altHTML("de-CH=https://x.test/de/a"),
	}))
	assert.Empty(t, out["https://x.test/de/a"].Findings)
	assert.Equal(t, []string{"https://x.test/fr/a does not name itself"}, messages(out["https://x.test/fr/a"].Findings))

	_, err := Load([]byte("rules:\n  - {id: a, type: count, select: [a], min: 1, self: true}\n"))
	assert.ErrorContains(t, err, "self is only for reference and reciprocal rules")
}

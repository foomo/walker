package sitecheck

import (
	"net/url"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const referenceRules = `
rules:
  - id: no-apex
    tags: [canonical]
    type: reference
    sources:
      - {select: 'link[rel=canonical]', attr: href}
      - {select: 'link[rel=alternate][hreflang]', attr: href}
      - {select: 'meta[property="og:url"]', attr: content}
      - {select: 'script[type="application/ld+json"]', jsonld: [url, "@id", item]}
      - {select: 'a[href]', attr: href}
    forbid-url: '^http://|^https://example\.com(/|$)'
    ignore: ['http://www.w3.org/']
`

const cleanPage = `<html><head>
<link rel="canonical" href="https://www.example.com/de/damen">
<link rel="alternate" hreflang="fr" href="https://www.example.com/fr/femmes">
<meta property="og:url" content="https://www.example.com/de/damen">
<script type="application/ld+json">{"@context":"https://schema.org","@type":"WebPage","url":"https://www.example.com/de/damen",
"breadcrumb":{"@type":"BreadcrumbList","itemListElement":[{"@type":"ListItem","item":{"@id":"https://www.example.com/de"}},{"@type":"ListItem","item":"https://www.example.com/de/damen"}]}}</script>
</head><body><a href="/de/herren">m</a><a href="https://other.org/">x</a><a href="http://www.w3.org/1999/xhtml">w</a></body></html>`

func TestReference_Clean(t *testing.T) {
	r := mustLoad(t, referenceRules)
	assert.Empty(t, evaluateDocument(t, r, "https://www.example.com/de/damen", cleanPage))
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(cleanPage))
	require.NoError(t, err)
	u, _ := url.Parse("https://www.example.com/de/damen")
	assert.Equal(t, []string{"no-apex"}, r.CheckDocument(doc, u).Ran)
}

func TestReference_Violations(t *testing.T) {
	r := mustLoad(t, referenceRules)
	page := `<html><head>
<link rel="canonical" href="https://example.com/de/damen">
<link rel="alternate" hreflang="fr" href="http://www.example.com/fr/femmes">
<meta property="og:url" content="https://example.com/de/damen">
<script type="application/ld+json">{"url":"http://www.example.com/","publisher":{"@id":"https://example.com/#org"},"breadcrumb":{"itemListElement":[{"item":"http://www.example.com/de"}]}}</script>
<script type="application/ld+json">{not json</script>
</head><body><a href="//example.com/x">x</a><a href="/ok">ok</a></body></html>`
	findings := evaluateDocument(t, r, "https://www.example.com/de/damen", page)
	got := messages(findings)
	require.Len(t, got, 7)
	for _, want := range []string{
		"link[rel=canonical] href=https://example.com/de/damen",
		"link[rel=alternate][hreflang] href=http://www.example.com/fr/femmes",
		"meta[property=\"og:url\"] content=https://example.com/de/damen",
		"jsonld url=http://www.example.com/",
		"jsonld @id=https://example.com/#org",
		"jsonld item=http://www.example.com/de",
		"a[href] href=//example.com/x",
	} {
		assert.Contains(t, got, want+" matches the forbidden pattern")
	}
	assert.Equal(t, "https://www.example.com/de/damen", findings[0].URL)
	assert.Equal(t, []string{"canonical"}, findings[0].Tags)
}

func TestReference_RequireURL(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: canonical-on-www
    type: reference
    sources: [{select: 'link[rel=canonical]', attr: href}]
    require-url: '^https://www\.example\.com/'
`)
	assert.Empty(t, evaluateDocument(t, r, "https://www.example.com/a", `<link rel="canonical" href="/de/a">`))
	got := messages(evaluateDocument(t, r, "https://www.example.com/a", `<link rel="canonical" href="https://example.com/de/a">`))
	assert.Equal(t, []string{"link[rel=canonical] href=https://example.com/de/a does not match the required pattern"}, got)
}

func TestReference_NothingSelectedStillRuns(t *testing.T) {
	r := mustLoad(t, referenceRules)
	assert.Empty(t, evaluateDocument(t, r, "https://www.example.com/", "<html></html>"))
}

func TestReference_Lint(t *testing.T) {
	for name, src := range map[string]string{
		"no sources":      "rules:\n  - id: a\n    type: reference\n    forbid-url: x\n",
		"no pattern":      "rules:\n  - id: a\n    type: reference\n    sources: [{select: a, attr: href}]\n",
		"bad selector":    "rules:\n  - id: a\n    type: reference\n    sources: [{select: '[', attr: href}]\n    forbid-url: x\n",
		"no attr":         "rules:\n  - id: a\n    type: reference\n    sources: [{select: a}]\n    forbid-url: x\n",
		"attr and jsonld": "rules:\n  - id: a\n    type: reference\n    sources: [{select: a, attr: href, jsonld: [url]}]\n    forbid-url: x\n",
		"bad regex":       "rules:\n  - id: a\n    type: reference\n    sources: [{select: a, attr: href}]\n    forbid-url: '('\n",
		"on a header":     "rules:\n  - id: a\n    type: header\n    name: X\n    count: 1\n    forbid-url: x\n",
	} {
		_, err := Load([]byte(src))
		assert.Error(t, err, name)
	}
}

const selfRule = `
rules:
  - id: self-canonical
    type: reference
    self: true
    sources: [{select: 'link[rel=canonical]', attr: href}]
`

func TestReference_Self(t *testing.T) {
	r := mustLoad(t, selfRule)
	const page = "https://www.example.com/de/damen"
	assert.Empty(t, evaluateDocument(t, r, page, `<link rel="canonical" href="/de/damen">`))
	assert.Empty(t, evaluateDocument(t, r, page, `<html></html>`))
	got := messages(evaluateDocument(t, r, page, `<link rel="canonical" href="https://www.example.com/de/herren">`))
	assert.Equal(t, []string{"link[rel=canonical] href=https://www.example.com/de/herren is not the page's own url"}, got)
}

func TestReference_SelfLint(t *testing.T) {
	for name, tc := range map[string]struct{ src, want string }{
		"with require-url": {"rules:\n  - id: a\n    type: reference\n    self: true\n    require-url: x\n    sources: [{select: a, attr: href}]\n", "self is exclusive with forbid-url and require-url"},
		"with forbid-url":  {"rules:\n  - id: a\n    type: reference\n    self: true\n    forbid-url: x\n    sources: [{select: a, attr: href}]\n", "self is exclusive with forbid-url and require-url"},
		"on a status rule": {"rules:\n  - id: a\n    type: status\n    self: true\n    expect: ['200']\n", "self is only for reference rules"},
	} {
		_, err := Load([]byte(tc.src))
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), tc.want, name)
	}
}

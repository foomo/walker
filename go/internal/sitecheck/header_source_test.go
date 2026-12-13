package sitecheck

import (
	"testing"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const headerSourceRules = `
rules:
  - id: link-header-agrees-with-html
    tags: [header-source]
    type: equal
    normalize: [url]
    optional: true
    sources:
      - {header: Link, regex: '<([^>]+)>;\s*rel="?canonical'}
      - {select: 'link[rel=canonical]', attr: href}
`

func TestHeaderSource(t *testing.T) {
	r := mustLoad(t, headerSourceRules)
	pageURL := mustURL(t, "https://www.example.com/de/damen")
	html := parseDoc(t, `<html><head><link rel="canonical" href="https://www.example.com/de/damen"></head></html>`)
	ctx := func(lines ...string) PageContext {
		return PageContext{Evidence: &vo.ResponseEvidence{Hops: []vo.Hop{hop(pageURL.String(), 200, lines...)}}}
	}

	t.Run("equal passes", func(t *testing.T) {
		out := r.CheckPage(t.Context(), html, pageURL, ctx(`Link: <https://www.example.com/de/damen>; rel="canonical"`))
		assert.Empty(t, out.Findings)
		assert.Equal(t, []string{"link-header-agrees-with-html"}, out.Ran)
	})
	t.Run("other rels and several entries", func(t *testing.T) {
		out := r.CheckPage(t.Context(), html, pageURL, ctx(`Link: <https://www.example.com/de/damen?page=2>; rel=next, <https://www.example.com/de/damen>; rel=canonical`))
		assert.Empty(t, out.Findings)
	})
	t.Run("several lines", func(t *testing.T) {
		out := r.CheckPage(t.Context(), html, pageURL, ctx(`Link: </p>; rel=preload`, `Link: <https://www.example.com/de/damen>; rel="canonical"`))
		assert.Empty(t, out.Findings)
	})
	t.Run("different fails", func(t *testing.T) {
		out := r.CheckPage(t.Context(), html, pageURL, ctx(`Link: <https://www.example.com/de/herren>; rel="canonical"`))
		require.Len(t, out.Findings, 1)
		assert.Contains(t, out.Findings[0].Message, "header Link")
		assert.Contains(t, out.Findings[0].Message, "https://www.example.com/de/herren")
	})
	t.Run("absent passes when optional", func(t *testing.T) {
		out := r.CheckPage(t.Context(), html, pageURL, ctx())
		assert.Empty(t, out.Findings)
		assert.Empty(t, out.Ran)
	})
	t.Run("absent fails when required", func(t *testing.T) {
		required := mustLoad(t, `
rules:
  - id: e
    type: equal
    sources:
      - {header: Link, regex: '<([^>]+)>;\s*rel="?canonical'}
      - {select: 'link[rel=canonical]', attr: href}
`)
		out := required.CheckPage(t.Context(), html, pageURL, ctx())
		require.Len(t, out.Findings, 1)
		assert.Contains(t, out.Findings[0].Message, "no value found")
	})
	t.Run("without evidence there is no header", func(t *testing.T) {
		assert.Empty(t, r.CheckDocument(html, pageURL).Ran)
	})
	t.Run("the header is kept as evidence", func(t *testing.T) {
		assert.Contains(t, r.HeaderNames(), "Link")
	})
	t.Run("a header text rule", func(t *testing.T) {
		text := mustLoad(t, `
rules:
  - id: t
    type: text
    sources: [{header: Content-Language}]
    equals: [de]
`)
		assert.Empty(t, text.CheckPage(t.Context(), html, pageURL, ctx("Content-Language: de")).Findings)
		assert.Len(t, text.CheckPage(t.Context(), html, pageURL, ctx("Content-Language: fr")).Findings, 1)
		assert.Contains(t, text.HeaderNames(), "Content-Language")
	})
	t.Run("lint", func(t *testing.T) {
		for rule, want := range map[string]string{
			"{id: a, type: oracle, field: f, sources: [{header: Link}]}":                           "header",
			"{id: a, type: equal, sources: [{header: Link, attr: href}, {select: a, attr: href}]}": "exactly one of",
			"{id: a, type: equal, sources: [{header: Link, select: a}, {select: a, attr: href}]}":  "header takes no select",
			"{id: a, type: reference, forbid-url: x, sources: [{header: Link}]}":                   "header",
		} {
			_, err := Load([]byte("rules:\n  - " + rule + "\n"))
			require.Error(t, err, rule)
			assert.Contains(t, err.Error(), want)
		}
	})
}

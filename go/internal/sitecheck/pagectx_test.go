package sitecheck

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const errorPageRules = `
rules:
  - id: error-pages-have-no-foreign-canonical
    type: reference
    self: true
    on-status: [404, 410]
    sources:
      - {select: 'link[rel=canonical]', attr: href}
  - id: ok-pages-have-a-title
    type: count
    select: [title]
    count: 1
`

func TestOnStatus(t *testing.T) {
	r := mustLoad(t, errorPageRules)
	pageURL := mustURL(t, "https://www.example.com/gone")
	foreign := parseDoc(t, `<html><head><link rel="canonical" href="https://www.example.com/other"></head></html>`)
	self := parseDoc(t, `<html><head><link rel="canonical" href="https://www.example.com/gone"></head></html>`)
	none := parseDoc(t, `<html><head></head></html>`)

	t.Run("a 404 page with a canonical elsewhere fails", func(t *testing.T) {
		out := r.CheckPage(t.Context(), foreign, pageURL, PageContext{Status: 404})
		require.Len(t, out.Findings, 1)
		assert.Equal(t, "error-pages-have-no-foreign-canonical", out.Findings[0].Rule)
		assert.Equal(t, pageURL.String(), out.Findings[0].URL)
		assert.Equal(t, []string{"error-pages-have-no-foreign-canonical"}, out.Ran)
	})
	t.Run("a self canonical or none passes", func(t *testing.T) {
		for _, doc := range []*goquery.Document{self, none} {
			out := r.CheckPage(t.Context(), doc, pageURL, PageContext{Status: 410})
			assert.Empty(t, out.Findings)
			assert.Equal(t, []string{"error-pages-have-no-foreign-canonical"}, out.Ran)
		}
	})
	t.Run("a 200 page is unaffected", func(t *testing.T) {
		out := r.CheckPage(t.Context(), foreign, pageURL, PageContext{Status: 200})
		assert.Equal(t, []string{"ok-pages-have-a-title"}, out.Ran)
		for _, f := range out.Findings {
			assert.NotEqual(t, "error-pages-have-no-foreign-canonical", f.Rule)
		}
	})
	t.Run("an unknown status counts as 200", func(t *testing.T) {
		assert.Equal(t, []string{"ok-pages-have-a-title"}, r.CheckPage(t.Context(), foreign, pageURL, PageContext{}).Ran)
		assert.Equal(t, []string{"ok-pages-have-a-title"}, r.CheckDocument(foreign, pageURL).Ran)
	})
	t.Run("a 500 page runs neither", func(t *testing.T) {
		assert.Empty(t, r.CheckPage(t.Context(), foreign, pageURL, PageContext{Status: 500}).Ran)
	})
	t.Run("status classes and 3xx", func(t *testing.T) {
		r := mustLoad(t, "rules:\n  - {id: a, type: count, select: [h1], count: 1, on-status: [4xx, 3xx]}\n")
		doc := parseDoc(t, "<html></html>")
		for status, want := range map[int]bool{200: false, 301: true, 404: true, 410: true, 500: false} {
			assert.Equal(t, want, len(r.CheckPage(t.Context(), doc, pageURL, PageContext{Status: status}).Ran) == 1, "status %d", status)
		}
	})
	t.Run("which statuses ask for a body", func(t *testing.T) {
		assert.True(t, r.WantsStatus(404))
		assert.True(t, r.WantsStatus(410))
		assert.False(t, r.WantsStatus(500))
		assert.False(t, r.WantsStatus(301))
		assert.False(t, r.WantsRedirectBodies())
		r3 := mustLoad(t, "rules:\n  - {id: a, type: count, select: [h1], count: 1, on-status: [3xx]}\n")
		assert.True(t, r3.WantsStatus(302))
		assert.True(t, r3.WantsRedirectBodies())
	})
	t.Run("lint", func(t *testing.T) {
		for rule, want := range map[string]string{
			"{id: a, type: count, select: [h1], count: 1, on-status: [abc]}":                                 "on-status",
			"{id: a, type: unique, group-by: '^(/)', sources: [{select: h1, text: true}], on-status: [404]}": "on-status",
			"{id: a, type: status, expect: ['200'], on-status: [404]}":                                       "on-status",
		} {
			_, err := Load([]byte("rules:\n  - " + rule + "\n"))
			require.Error(t, err, rule)
			assert.Contains(t, err.Error(), want)
		}
	})
}

func TestWhenRobotsAndIndexable(t *testing.T) {
	robots, err := ParseRobots(200, []byte("User-agent: *\nDisallow: /private/\n\nUser-agent: Googlebot\nDisallow: /g/\n"))
	require.NoError(t, err)
	provider := func(context.Context, *url.URL) (*Robots, error) { return robots, nil }
	rules := func(when string) *Rules {
		return mustLoad(t, "rules:\n  - {id: c, type: count, select: [h1], count: 1, when: "+when+"}\n")
	}
	doc := parseDoc(t, "<html><body></body></html>")
	ran := func(r *Rules, page string, pc PageContext) bool {
		return len(r.CheckPage(t.Context(), doc, mustURL(t, page), pc).Ran) == 1
	}

	t.Run("robots disallowed", func(t *testing.T) {
		r := rules("{robots: disallowed}")
		assert.True(t, ran(r, "https://www.example.com/private/x", PageContext{Robots: provider}))
		assert.False(t, ran(r, "https://www.example.com/public/x", PageContext{Robots: provider}))
	})
	t.Run("robots allowed", func(t *testing.T) {
		r := rules("{robots: allowed}")
		assert.False(t, ran(r, "https://www.example.com/private/x", PageContext{Robots: provider}))
		assert.True(t, ran(r, "https://www.example.com/public/x", PageContext{Robots: provider}))
	})
	t.Run("agent picks the group", func(t *testing.T) {
		r := rules("{robots: disallowed, agent: Googlebot}")
		assert.True(t, ran(r, "https://www.example.com/g/x", PageContext{Robots: provider}))
		assert.False(t, ran(r, "https://www.example.com/private/x", PageContext{Robots: provider}))
	})
	t.Run("robots.txt that cannot be read is a finding, not a pass", func(t *testing.T) {
		r := rules("{robots: disallowed}")
		broken := func(context.Context, *url.URL) (*Robots, error) { return nil, errors.New("boom") }
		for _, pc := range []PageContext{{Robots: broken}, {}} {
			out := r.CheckPage(t.Context(), doc, mustURL(t, "https://www.example.com/x"), pc)
			require.Len(t, out.Findings, 1)
			assert.Contains(t, out.Findings[0].Message, "robots.txt")
			assert.Equal(t, []string{"c"}, out.Ran)
		}
	})
	t.Run("indexable false", func(t *testing.T) {
		r := rules("{indexable: false}")
		noindex := parseDoc(t, `<html><head><meta name="robots" content="noindex"></head></html>`)
		assert.Len(t, r.CheckPage(t.Context(), noindex, mustURL(t, "https://www.example.com/x"), PageContext{}).Ran, 1)
		assert.Empty(t, r.CheckPage(t.Context(), doc, mustURL(t, "https://www.example.com/x"), PageContext{}).Ran)
		header := &vo.ResponseEvidence{Hops: []vo.Hop{hop("https://www.example.com/x", 200, "X-Robots-Tag: noindex")}}
		assert.Len(t, r.CheckPage(t.Context(), doc, mustURL(t, "https://www.example.com/x"), PageContext{Evidence: header}).Ran, 1)
	})
	t.Run("indexable true", func(t *testing.T) {
		r := rules("{indexable: true}")
		noindex := parseDoc(t, `<html><head><meta name="googlebot" content="none"></head></html>`)
		assert.Empty(t, r.CheckPage(t.Context(), noindex, mustURL(t, "https://www.example.com/x"), PageContext{}).Ran)
		assert.Len(t, r.CheckPage(t.Context(), doc, mustURL(t, "https://www.example.com/x"), PageContext{}).Ran, 1)
	})
	t.Run("the header is kept as evidence", func(t *testing.T) {
		assert.Contains(t, rules("{indexable: false}").HeaderNames(), "X-Robots-Tag")
		assert.NotContains(t, rules("{robots: allowed}").HeaderNames(), "X-Robots-Tag")
	})
	t.Run("lint", func(t *testing.T) {
		for rule, want := range map[string]string{
			"{id: a, type: count, select: [h1], count: 1, when: {robots: maybe}}":                                   "robots",
			"{id: a, type: unique, group-by: '^(/)', sources: [{select: h1, text: true}], when: {robots: allowed}}": "robots",
			"{id: a, type: status, expect: ['200'], when: {indexable: true}}":                                       "indexable",
			"{id: a, type: count, select: [h1], count: 1, when: {agent: x}}":                                        "agent",
		} {
			_, err := Load([]byte("rules:\n  - " + rule + "\n"))
			require.Error(t, err, rule)
			assert.Contains(t, err.Error(), want)
		}
	})
}

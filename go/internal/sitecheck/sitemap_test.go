package sitecheck

import (
	"context"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sitemapRules = `
rules:
  - id: sitemap-www
    tags: [canonical]
    type: sitemap
    forbid-url: '^http://|^https://example\.com(/|$)'
`

const urlset = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">
<url><loc>https://www.example.com/de/damen</loc>
<xhtml:link rel="alternate" hreflang="fr" href="https://www.example.com/fr/femmes"/></url>
<url><loc> http://www.example.com/de/herren </loc>
<xhtml:link rel="alternate" hreflang="fr" href="https://example.com/fr/hommes"/></url>
</urlset>`

func TestSitemap_Urlset(t *testing.T) {
	r := mustLoad(t, sitemapRules)
	loc, _ := url.Parse("https://www.example.com/sitemap.xml")
	out := r.CheckSitemap(t.Context(), []byte(urlset), loc, nil)
	assert.Equal(t, []string{"sitemap-www"}, out.Ran)
	assert.Equal(t, []string{
		"loc=http://www.example.com/de/herren matches the forbidden pattern",
		"xhtml:link href=https://example.com/fr/hommes matches the forbidden pattern",
	}, messages(out.Findings))
	assert.Equal(t, "https://www.example.com/sitemap.xml", out.Findings[0].URL)
}

const index = `<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
<sitemap><loc>https://www.example.com/sitemap-de.xml</loc></sitemap>
<sitemap><loc>https://www.example.com/sitemap-fr.xml</loc></sitemap></sitemapindex>`

func TestSitemap_IndexIsNotFollowedByDefault(t *testing.T) {
	r := mustLoad(t, sitemapRules)
	loc, _ := url.Parse("https://www.example.com/sitemap_index.xml")
	fetch := func(context.Context, string) ([]byte, error) { t.Fatal("fetched"); return nil, nil }
	out := r.CheckSitemap(t.Context(), []byte(index), loc, fetch)
	assert.Empty(t, out.Findings)
}

func TestSitemap_Follow(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: s\n    type: sitemap\n    follow: true\n    sample: 2\n    forbid-url: '^http://'\n")
	loc, _ := url.Parse("https://www.example.com/sitemap_index.xml")
	pages := map[string]string{
		"https://www.example.com/sitemap-de.xml": urlset,
		"https://www.example.com/sitemap-fr.xml": "<html>",
	}
	var fetched []string
	fetch := func(_ context.Context, u string) ([]byte, error) {
		fetched = append(fetched, u)
		return []byte(pages[u]), nil
	}
	out := r.CheckSitemap(t.Context(), []byte(index), loc, fetch)
	assert.Equal(t, []string{"https://www.example.com/sitemap-de.xml", "https://www.example.com/sitemap-fr.xml"}, fetched)
	got := messages(out.Findings)
	require.Len(t, got, 2)
	assert.Equal(t, "loc=http://www.example.com/de/herren matches the forbidden pattern", got[0])
	assert.Contains(t, got[1], "not a sitemap")
	assert.Equal(t, "https://www.example.com/sitemap-de.xml", out.Findings[0].URL, "the finding names the sitemap it is in")
	assert.Equal(t, []string{"s"}, out.Ran)

	fetched = nil
	failing := func(context.Context, string) ([]byte, error) { return nil, assert.AnError }
	out = r.CheckSitemap(t.Context(), []byte(index), loc, failing)
	assert.Len(t, out.Findings, 2)
	assert.Contains(t, out.Findings[0].Message, "sitemap not loaded")

	r = mustLoad(t, "rules:\n  - id: s\n    type: sitemap\n    follow: true\n    sample: 1\n    forbid-url: '^http://'\n")
	fetched = nil
	r.CheckSitemap(t.Context(), []byte(index), loc, fetch)
	assert.Len(t, fetched, 1, "sample caps the sitemaps of an index")
}

func TestSitemap_FollowStopsAtTheDepthLimit(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: s\n    type: sitemap\n    follow: true\n    forbid-url: '^http://'\n")
	loc, _ := url.Parse("https://x/i.xml")
	self := `<sitemapindex><sitemap><loc>https://x/i.xml</loc></sitemap></sitemapindex>`
	n := 0
	fetch := func(context.Context, string) ([]byte, error) { n++; return []byte(self), nil }
	r.CheckSitemap(t.Context(), []byte(self), loc, fetch)
	assert.Equal(t, maxSitemapDepth, n)
}

func TestSitemap_NotXML(t *testing.T) {
	r := mustLoad(t, sitemapRules)
	loc, _ := url.Parse("https://www.example.com/sitemap.xml")
	out := r.CheckSitemap(t.Context(), []byte("<html><body>not a sitemap"), loc, nil)
	require.Len(t, out.Findings, 1)
	assert.Contains(t, out.Findings[0].Message, "not a sitemap")
}

func TestSitemap_WhenURLSelectsSitemaps(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: only-main
    type: sitemap
    when: {url: 'sitemap_index'}
    forbid-url: '^http://'
`)
	a, _ := url.Parse("https://www.example.com/sitemap.xml")
	b, _ := url.Parse("https://www.example.com/sitemap_index.xml")
	bad := `<urlset><url><loc>http://x/</loc></url></urlset>`
	out := r.CheckSitemap(t.Context(), []byte(bad), a, nil)
	assert.Empty(t, out.Ran)
	out = r.CheckSitemap(t.Context(), []byte(bad), b, nil)
	assert.Equal(t, []string{"only-main"}, out.Ran)
	assert.Len(t, out.Findings, 1)
}

func TestSitemap_Lint(t *testing.T) {
	_, err := Load([]byte("rules:\n  - id: a\n    type: sitemap\n"))
	require.Error(t, err, "needs a pattern")
	_, err = Load([]byte("rules:\n  - id: a\n    type: sitemap\n    forbid-url: x\n    sample: -1\n"))
	assert.Error(t, err)
}

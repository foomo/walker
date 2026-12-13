package sitecheck

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSitemapDoc(t *testing.T) {
	doc, err := parseSitemapDoc([]byte(`<urlset xmlns:xhtml="http://www.w3.org/1999/xhtml" xmlns:image="i">
<url><loc>https://x.test/de/a</loc>
<xhtml:link rel="alternate" hreflang="fr-CH" href="https://x.test/fr/a"/>
<image:image><image:loc>https://x.test/img.png</image:loc></image:image></url>
<url><loc>https://x.test/de/b</loc></url></urlset>`))
	require.NoError(t, err)
	assert.False(t, doc.index)
	assert.Equal(t, []vo.SitemapEntry{
		{Loc: "https://x.test/de/a", Links: []vo.SitemapLink{{Href: "https://x.test/fr/a", Attrs: map[string]string{"rel": "alternate", "hreflang": "fr-CH", "href": "https://x.test/fr/a"}}}},
		{Loc: "https://x.test/de/b"},
	}, doc.entries, "image:loc is not the loc of the entry")

	doc, err = parseSitemapDoc([]byte(index))
	require.NoError(t, err)
	assert.True(t, doc.index)
	assert.Len(t, doc.entries, 2)

	_, err = parseSitemapDoc([]byte("<html>"))
	assert.Error(t, err)
}

func TestSitemapLocs(t *testing.T) {
	locs, isIndex, err := SitemapLocs([]byte(index))
	require.NoError(t, err)
	assert.True(t, isIndex)
	assert.Equal(t, []string{"https://www.example.com/sitemap-de.xml", "https://www.example.com/sitemap-fr.xml"}, locs)
}

const setRules = `
rules:
  - id: cover
    type: sitemap-coverage
    key: hreflang
    key-regex: '^([a-z]{2})-'
    sitemaps: 'sitemap-{key}-page\.xml$'
    sources:
      - {select: 'link[rel=alternate][hreflang]', attr: href}
  - id: agree
    type: sitemap-agree
    key: hreflang
    key-regex: '^([a-z]{2})-'
    sitemaps: 'sitemap-{key}-page\.xml$'
    sources:
      - {select: 'link[rel=alternate][hreflang]', attr: href}
`

func entry(loc string, links ...string) vo.SitemapEntry {
	e := vo.SitemapEntry{Loc: loc}
	for _, l := range links {
		code, href, _ := strings.Cut(l, "=")
		e.Links = append(e.Links, vo.SitemapLink{Href: href, Attrs: map[string]string{"rel": "alternate", "hreflang": code, "href": href}})
	}
	return e
}

func set(name string, entries ...vo.SitemapEntry) vo.SitemapSet {
	u := fmt.Sprintf("https://x.test/sitemap-%s-page.xml", name)
	return vo.SitemapSet{URL: u, Probe: "https://x.test/sitemap_index.xml", Entries: entries}
}

func pageSet() map[string]string {
	de := altHTML("de-CH=https://x.test/de/a", "fr-CH=https://x.test/fr/a", "x-default=https://x.test/de/a")
	return map[string]string{"https://x.test/de/a": de, "https://x.test/fr/a": de}
}

func TestSitemapCoverage_Consistent(t *testing.T) {
	r := mustLoad(t, setRules)
	out := r.CheckSitemapCoverage(refsOf(t, r, pageSet()), []vo.SitemapSet{
		set("de", entry("https://x.test/de/a")), set("fr", entry("https://x.test/fr/a")),
	})
	for k, o := range out {
		assert.Empty(t, o.Findings, k)
	}
	assert.Equal(t, []string{"cover"}, out["https://x.test/de/a"].Ran)
	assert.Equal(t, []string{"cover"}, out["https://x.test/sitemap_index.xml"].Ran)
}

func TestSitemapCoverage_AnnotatedButNotListed(t *testing.T) {
	r := mustLoad(t, setRules)
	out := r.CheckSitemapCoverage(refsOf(t, r, pageSet()), []vo.SitemapSet{
		set("de", entry("https://x.test/de/a")), set("fr"),
	})
	for _, page := range []string{"https://x.test/de/a", "https://x.test/fr/a"} {
		require.Len(t, out[page].Findings, 1, page)
		assert.Equal(t, "references https://x.test/fr/a as fr, which the sitemaps matching sitemap-fr-page\\.xml$ do not list", out[page].Findings[0].Message)
	}
}

func TestSitemapCoverage_ListedButNotAnnotated(t *testing.T) {
	r := mustLoad(t, setRules)
	out := r.CheckSitemapCoverage(refsOf(t, r, pageSet()), []vo.SitemapSet{
		set("de", entry("https://x.test/de/a")), set("fr", entry("https://x.test/fr/a"), entry("https://x.test/fr/ghost")),
	})
	carrier := out["https://x.test/sitemap_index.xml"]
	require.Len(t, carrier.Findings, 1)
	assert.Equal(t, "https://x.test/sitemap-fr-page.xml", carrier.Findings[0].URL)
	assert.Equal(t, "lists https://x.test/fr/ghost, which no page of the run references for this sitemap", carrier.Findings[0].Message)
}

func TestSitemapCoverage_ExpectOneDirection(t *testing.T) {
	r := mustLoad(t, strings.Replace(setRules, "    key: hreflang\n", "    key: hreflang\n    expect: [referenced-listed]\n", 1))
	out := r.CheckSitemapCoverage(refsOf(t, r, pageSet()), []vo.SitemapSet{
		set("de", entry("https://x.test/de/a")), set("fr", entry("https://x.test/fr/a"), entry("https://x.test/fr/ghost")),
	})
	assert.Empty(t, out["https://x.test/sitemap_index.xml"].Findings)
}

func TestSitemapCoverage_NoSitemapLoaded(t *testing.T) {
	r := mustLoad(t, setRules)
	out := r.CheckSitemapCoverage(refsOf(t, r, pageSet()), nil)
	require.NotEmpty(t, out["https://x.test/de/a"].Findings)
	assert.Contains(t, out["https://x.test/de/a"].Findings[0].Message, "no sitemap matching")
}

func TestSitemapCoverage_SitemapThatDidNotLoad(t *testing.T) {
	r := mustLoad(t, setRules)
	broken := set("fr")
	broken.Error = "404 Not Found"
	out := r.CheckSitemapCoverage(refsOf(t, r, pageSet()), []vo.SitemapSet{set("de", entry("https://x.test/de/a")), broken})
	carrier := out["https://x.test/sitemap_index.xml"]
	require.Len(t, carrier.Findings, 1)
	assert.Equal(t, "sitemap not loaded: 404 Not Found", carrier.Findings[0].Message)
}

func TestSitemapAgree(t *testing.T) {
	r := mustLoad(t, setRules)
	de := entry("https://x.test/de/a", "de-CH=https://x.test/de/a", "fr-CH=https://x.test/fr/a", "x-default=https://x.test/de/a")
	out := r.CheckSitemapAgree(refsOf(t, r, pageSet()), []vo.SitemapSet{set("de", de)})
	assert.Empty(t, out["https://x.test/de/a"].Findings)
	assert.Equal(t, []string{"agree"}, out["https://x.test/de/a"].Ran)

	short := entry("https://x.test/de/a", "de-CH=https://x.test/de/a", "it-CH=https://x.test/it/a")
	out = r.CheckSitemapAgree(refsOf(t, r, pageSet()), []vo.SitemapSet{set("de", short)})
	require.Len(t, out["https://x.test/de/a"].Findings, 1)
	assert.Equal(t, "the head and the sitemap entry in https://x.test/sitemap-de-page.xml differ: only in the head fr=https://x.test/fr/a; only in the sitemap it=https://x.test/it/a", out["https://x.test/de/a"].Findings[0].Message)

	none := entry("https://x.test/de/a")
	out = r.CheckSitemapAgree(refsOf(t, r, pageSet()), []vo.SitemapSet{set("de", none)})
	assert.Len(t, out["https://x.test/de/a"].Findings, 1, "an entry without links disagrees with a page that has some")

	r = mustLoad(t, strings.Replace(setRules, "  - id: agree\n    type: sitemap-agree\n", "  - id: agree\n    type: sitemap-agree\n    optional: true\n", 1))
	out = r.CheckSitemapAgree(refsOf(t, r, pageSet()), []vo.SitemapSet{set("de", none)})
	assert.Empty(t, out["https://x.test/de/a"].Findings, "optional: the sitemap may leave the links to the head")

	out = r.CheckSitemapAgree(refsOf(t, r, pageSet()), []vo.SitemapSet{set("de", entry("https://x.test/de/other"))})
	assert.Empty(t, out["https://x.test/de/other"].Findings, "a page outside the run is not judged")
}

func TestCollectSitemaps(t *testing.T) {
	r := mustLoad(t, setRules)
	loc, _ := url.Parse("https://www.example.com/sitemap_index.xml")
	fetch := func(_ context.Context, u string) ([]byte, error) {
		if strings.HasSuffix(u, "-fr.xml") {
			return nil, assert.AnError
		}
		return []byte(urlset), nil
	}
	sets := r.CollectSitemaps(t.Context(), []byte(index), loc, fetch)
	require.Len(t, sets, 2)
	assert.Equal(t, "https://www.example.com/sitemap-de.xml", sets[0].URL)
	assert.Len(t, sets[0].Entries, 2)
	assert.Equal(t, "https://www.example.com/sitemap_index.xml", sets[0].Probe)
	assert.Equal(t, "https://www.example.com/sitemap-fr.xml", sets[1].URL)
	assert.NotEmpty(t, sets[1].Error)

	sets = r.CollectSitemaps(t.Context(), []byte(urlset), loc, nil)
	require.Len(t, sets, 1)
	assert.Equal(t, loc.String(), sets[0].URL, "a urlset is its own set")

	sets = r.CollectSitemaps(t.Context(), []byte("<html>"), loc, nil)
	require.Len(t, sets, 1)
	assert.Contains(t, sets[0].Error, "not a sitemap")

	none := mustLoad(t, sitemapRules)
	assert.Nil(t, none.CollectSitemaps(t.Context(), []byte(urlset), loc, nil), "nothing is read without a rule that compares sitemaps")
}

package sitecheck

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const hreflangExample = "../../../docs/hreflang.checks.yaml"

func hreflangPage(self string, alternates ...string) string {
	return fmt.Sprintf(`<html><head><link rel="canonical" href="%s">%s</head><body><a href="%s">self</a></body></html>`,
		self, altLinks(alternates...), self)
}

func TestHreflangExample(t *testing.T) {
	r, err := LoadFile(hreflangExample)
	require.NoError(t, err)
	assert.Len(t, r.Active(), 20)

	de := "https://www.example.com/de/a"
	full := []string{"de-CH=" + de, "fr-CH=https://www.example.com/fr/a", "it-CH=https://www.example.com/it/a", "x-default=" + de}
	findings := func(self string, alternates ...string) map[string]bool {
		u, _ := url.Parse(self)
		got := map[string]bool{}
		for _, f := range r.CheckDocument(parseDoc(t, hreflangPage(self, alternates...)), u).Findings {
			got[f.Rule] = true
		}
		return got
	}
	assert.Empty(t, findings(de, full...))

	assert.Equal(t, map[string]bool{"alternate-codes-are-valid": true}, findings(de, append(full[:3:3], "x-default="+de, "fr=https://www.example.com/fr/a")...),
		"a language without a region is no code of this site")
	assert.True(t, findings(de, append(full, "fr-CH=https://www.example.com/fr/a")...)["alternate-codes-are-distinct"])
	assert.True(t, findings(de, "de-CH="+de)["alternates-name-another-version"], "a lone self-reference")
	assert.True(t, findings(de, full[:3]...)["alternates-have-x-default"])
	assert.True(t, findings(de, "de-CH="+de, "fr-CH=https://www.example.com/fr/a", "it-CH=https://www.example.com/it/a", "x-default=https://www.example.com/")["x-default-is-the-default-language"],
		"x-default at the root")
	assert.Empty(t, findings(de), "a page without alternates has no block to judge")

	ids := map[string]int{}
	u, _ := url.Parse(de)
	doc := parseDoc(t, hreflangPage(de, full...))
	for _, ref := range r.CollectSubresources(doc, u) {
		ids[ref.Rule]++
	}
	for _, id := range []string{"alternate-answers-200", "alternate-canonical-is-itself", "alternate-is-indexable", "alternate-is-not-blocked"} {
		assert.Equal(t, 3, ids[id], id)
	}
}

func TestHreflangExampleAcrossPages(t *testing.T) {
	r, err := LoadFile(hreflangExample)
	require.NoError(t, err)
	site := "https://www.example.com"
	de, fr := site+"/de/a", site+"/fr/a"
	all := []string{"de-CH=" + de, "fr-CH=" + fr, "x-default=" + de}

	pages := func(frAlternates ...string) []PageRefSets {
		return []PageRefSets{
			collectRefs(t, r, de, hreflangPage(de, all...)),
			collectRefs(t, r, fr, hreflangPage(fr, frAlternates...)),
		}
	}
	reciprocal := r.CheckReciprocal(pages(all...))
	assert.Empty(t, reciprocal[de].Findings)
	assert.Empty(t, reciprocal[fr].Findings)

	reciprocal = r.CheckReciprocal(pages("fr-CH=" + fr))
	require.Len(t, reciprocal[fr].Findings, 1)
	assert.Equal(t, "alternates-name-each-other", reciprocal[fr].Findings[0].Rule)

	sitemaps := func(frLocs ...string) []vo.SitemapSet {
		sets := []vo.SitemapSet{{URL: site + "/sitemap-de-product.xml", Probe: site + "/sitemap_index.xml", Entries: []vo.SitemapEntry{{Loc: de}}}}
		entries := make([]vo.SitemapEntry, 0, len(frLocs))
		for _, l := range frLocs {
			entries = append(entries, vo.SitemapEntry{Loc: l})
		}
		return append(sets, vo.SitemapSet{URL: site + "/sitemap-fr-product.xml", Probe: site + "/sitemap_index.xml", Entries: entries})
	}
	cover := r.CheckSitemapCoverage(pages(all...), sitemaps(fr))
	assert.Empty(t, cover[de].Findings)
	assert.Empty(t, cover[site+"/sitemap_index.xml"].Findings)
	cover = r.CheckSitemapCoverage(pages(all...), sitemaps())
	assert.NotEmpty(t, cover[de].Findings, "fr is annotated, the fr sitemap does not list it")
}

func TestHreflangExampleSitemaps(t *testing.T) {
	r, err := LoadFile(hreflangExample)
	require.NoError(t, err)
	index, _ := url.Parse("https://www.example.com/sitemap_index.xml")
	listing := func(names ...string) []byte {
		body := "<sitemapindex>"
		var bodySb99 strings.Builder
		for _, n := range names {
			bodySb99.WriteString("<sitemap><loc>https://www.example.com/" + n + "</loc></sitemap>")
		}
		body += bodySb99.String()
		return []byte(body + "</sitemapindex>")
	}
	exact := listing("sitemap-de-category.xml", "sitemap-de-product.xml", "sitemap-fr-category.xml", "sitemap-fr-product.xml", "sitemap-it-category.xml", "sitemap-it-product.xml")
	assert.Empty(t, r.CheckSitemap(t.Context(), exact, index, nil).Findings)

	out := r.CheckSitemap(t.Context(), listing("sitemap-de-category.xml", "sitemap-de-extra.xml"), index, nil)
	got := messages(out.Findings)
	assert.Contains(t, got, "loc=https://www.example.com/sitemap-de-extra.xml is not in hreflang.sitemaps.txt")
	assert.Contains(t, got, "https://www.example.com/sitemap-de-product.xml from hreflang.sitemaps.txt is not listed")

	fr, _ := url.Parse("https://www.example.com/sitemap-fr-product.xml")
	out = r.CheckSitemap(t.Context(), []byte(`<urlset><url><loc>https://www.example.com/de/a</loc></url><url><loc>/fr/b</loc></url></urlset>`), fr, nil)
	got = messages(out.Findings)
	assert.Contains(t, got, "loc=https://www.example.com/de/a does not match the required pattern")
	assert.Contains(t, got, "loc=/fr/b is not an absolute url")
}

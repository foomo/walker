package sitecheck

import (
	"context"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCatalogueExample(t *testing.T) {
	r, err := LoadFile("../../../docs/catalogue.checks.yaml")
	require.NoError(t, err)

	blocked, err := ParseRobots(200, []byte("User-agent: *\nDisallow: /product/\nDisallow: /sale/"))
	require.NoError(t, err)
	check := func(page, html string) map[string][]string {
		out := r.CheckPage(t.Context(), parseDoc(t, html), mustURL(t, page), PageContext{
			Robots: func(context.Context, *url.URL) (*Robots, error) { return blocked, nil },
		})
		got := map[string][]string{}
		for _, f := range out.Findings {
			got[f.Rule] = append(got[f.Rule], f.Message)
		}
		return got
	}

	t.Run("clean variant page", func(t *testing.T) {
		got := check("https://www.example.com/shop/x", `<html><head></head><body></body></html>`)
		assert.Empty(t, got)
	})

	t.Run("variant", func(t *testing.T) {
		got := check("https://www.example.com/product/air-max--schwarz-4711",
			`<html><head><title>Air Max Schwarz in Schwarz</title><link rel="canonical" href="https://www.example.com/product/air-max-4711"><meta name="robots" content="noindex"></head><body><h1>Air Max Schwarz in Schwarz</h1><a data-swatch>red</a></body></html>`)
		assert.Contains(t, got, "variant-is-self-canonical")
		assert.Contains(t, got, "variant-swatcher-is-links")
		assert.Contains(t, got, "no-noindex-on-blocked-url")
		assert.NotContains(t, got, "variant-url-scheme")
		assert.NotContains(t, got, "edge-case-variant-is-noindex-follow")
		assert.Contains(t, got["variant-attribute-is-not-doubled"][0], `repeats the word "schwarz"`)
	})

	t.Run("url scheme", func(t *testing.T) {
		assert.Contains(t, check("https://www.example.com/product/air--max--schwarz-4711", `<html><body></body></html>`), "variant-url-scheme")
		assert.NotContains(t, check("https://www.example.com/product/air-max--dark-grey-4711", `<html><body></body></html>`), "variant-url-scheme")
	})

	t.Run("edge case variant", func(t *testing.T) {
		got := check("https://www.example.com/product/air-max--leopard-4711", `<html><head><meta name="robots" content="noindex, follow"></head></html>`)
		assert.NotContains(t, got, "edge-case-variant-is-noindex-follow")
		got = check("https://www.example.com/product/air-max--leopard-4711", `<html><head></head></html>`)
		assert.Contains(t, got, "edge-case-variant-is-noindex-follow")
	})

	t.Run("pagination", func(t *testing.T) {
		got := check("https://www.example.com/de/damen?page=2",
			`<html><head><link rel="canonical" href="https://www.example.com/de/damen"><link rel="next" href="?page=3"><meta name="description" content="Damen, Seite 3"><meta name="robots" content="noindex"></head></html>`)
		assert.Contains(t, got, "pagination-page-is-self-canonical")
		assert.Contains(t, got, "pagination-page-is-indexable")
		assert.Contains(t, got, "no-rel-next-prev")
		require.Contains(t, got, "pagination-description-names-the-page")
		assert.Contains(t, got["pagination-description-names-the-page"][0], "url")
	})

	t.Run("sort", func(t *testing.T) {
		got := check("https://www.example.com/de/damen?sort=price", `<html><head></head><body><a href="/de/damen?sort=new">x</a></body></html>`)
		assert.Contains(t, got, "sort-url-is-noindex")
		assert.Contains(t, got, "filter-and-sort-links-have-no-url")
	})

	t.Run("sold out", func(t *testing.T) {
		got := check("https://www.example.com/de/damen",
			`<html><head><meta name="robots" content="noindex"></head><body data-category-availability="soon"><div data-testid="product-tile"><a href="/p">p</a></div></body></html>`)
		assert.Contains(t, got, "sold-out-category-is-indexable")
		assert.Contains(t, got, "sold-out-category-has-note")
		assert.Contains(t, got, "sold-out-category-keeps-text")
		assert.NotContains(t, got, "sold-out-category-keeps-list")
		assert.Contains(t, got, "sold-out-category-links-are-disabled")
	})

	t.Run("sold out product", func(t *testing.T) {
		got := check("https://www.example.com/shop/p",
			`<html><body data-product-availability="out-of-stock"><button data-add-to-cart>buy</button><script type="application/ld+json">{"@type":"Product","offers":{"@type":"Offer","availability":"https://schema.org/InStock"}}</script></body></html>`)
		assert.Contains(t, got, "sold-out-product-cannot-be-bought")
		assert.Contains(t, got, "sold-out-product-says-out-of-stock")
	})
}

func TestCatalogueAcrossPages(t *testing.T) {
	r, err := LoadFile("../../../docs/catalogue.checks.yaml")
	require.NoError(t, err)
	var pages []PageValues
	for page, html := range map[string]string{
		"https://www.example.com/product/air-max--rot-4711":     `<html><head><title>Air Max Rot</title></head><body><h1>Air Max</h1></body></html>`,
		"https://www.example.com/product/air-max--schwarz-4711": `<html><head><title>Air Max Schwarz</title></head><body><h1>Air Max</h1></body></html>`,
		"https://www.example.com/de/damen":                      `<html><body><h1>Damen</h1><div data-testid="product-tile"><a href="/p/1">1</a></div></body></html>`,
		"https://www.example.com/de/damen?page=2":               `<html><body><h1>Damen</h1><div data-testid="product-tile"><a href="/p/1">1</a></div></body></html>`,
	} {
		u := mustURL(t, page)
		pages = append(pages, PageValues{Page: page, Values: r.CollectCrossPage(parseDoc(t, html), u)})
	}
	byRule := map[string]int{}
	for _, o := range r.CheckCrossPage(pages) {
		for _, f := range o.Findings {
			byRule[f.Rule]++
		}
	}
	assert.Equal(t, map[string]int{"variant-headings-differ": 2, "pagination-pages-do-not-overlap": 2}, byRule)
}

func TestURLSourceLint(t *testing.T) {
	_, err := Load([]byte("rules:\n  - {id: a, type: reference, sources: [{url: true}]}\n"))
	require.Error(t, err)
	_, err = Load([]byte("rules:\n  - {id: a, type: count, select: [p], sources: [{url: true}], max: 1}\n"))
	require.Error(t, err)
	_, err = Load([]byte("rules:\n  - {id: a, type: text, sources: [{url: true, select: p}]}\n"))
	require.Error(t, err)
}

func TestRepeatedWords(t *testing.T) {
	assert.Equal(t, []string{"schwarz"}, repeatedWords("Nike Air Max 90 Schwarz in Schwarz"))
	assert.Empty(t, repeatedWords("Nike Air Max 90 Schwarz in Rot, a a"))
}

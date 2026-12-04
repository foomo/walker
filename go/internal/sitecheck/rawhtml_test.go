package sitecheck

import (
	"net/url"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRawHTMLExample(t *testing.T) {
	r, err := LoadFile("../../../docs/raw-html.checks.yaml")
	require.NoError(t, err)
	assert.Equal(t, []string{"pdp", "plp"}, r.Tags())
	assert.True(t, r.NeedsRenderer())

	pdp, err := r.Select([]string{"pdp"}, nil)
	require.NoError(t, err)
	pageURL, err := url.Parse("https://www.example.com/product/1001")
	require.NoError(t, err)

	good := parseDoc(t, `<html><head><script type="application/ld+json">[
{"@type":"Product","name":"Shoe","offers":{"price":129.9,"priceCurrency":"CHF","availability":"https://schema.org/InStock"}},
{"@type":"BreadcrumbList","itemListElement":[{"position":1,"name":"Home"}]}]</script></head>
<body><main><h1>Brand Shoe</h1><img src="/i/1.jpg"><span data-testid="price">CHF 129.90</span><span data-testid="availability" data-availability="InStock">In stock</span>
<p data-testid="description">Product description.</p></main></body></html>`)
	out := pdp.CheckDocument(good, pageURL)
	assert.Empty(t, messages(out.Findings))
	for _, id := range []string{"pdp-structured-data", "pdp-price-is-structured-price", "pdp-currency-is-structured-currency", "pdp-availability-is-structured-availability", "pdp-price-is-catalogue-price", "pdp-description-is-complete", "images-have-a-url", "no-content-only-in-noscript"} {
		assert.True(t, slices.Contains(out.Ran, id), id)
	}

	fr, err := url.Parse("https://www.example.com/fr/product/1001")
	require.NoError(t, err)
	assert.Contains(t, messages(pdp.CheckDocument(good, fr).Findings), `[data-testid=description] text does not contain the description of the oracle: "Description du produit."`,
		"the entry of the page decides: the german description is not the french one")

	bad := parseDoc(t, `<html><body><main><h1>Brand Shoe</h1><img data-src="/i/1.jpg"><span data-testid="price">CHF 9.90</span><span data-testid="availability" data-availability="OutOfStock">Out</span>
<p data-testid="description">Product</p><noscript><a href="/only">x</a></noscript></main></body></html>`)
	got := map[string]bool{}
	for _, f := range pdp.CheckDocument(bad, pageURL).Findings {
		got[f.Rule] = true
	}
	for _, id := range []string{"pdp-structured-data", "pdp-price-is-catalogue-price", "pdp-description-is-complete", "images-have-a-url", "no-content-only-in-noscript"} {
		assert.True(t, got[id], id)
	}
}

func TestRawHTMLExample_Listing(t *testing.T) {
	r, err := LoadFile("../../../docs/raw-html.checks.yaml")
	require.NoError(t, err)
	plp, err := r.Select([]string{"plp"}, nil)
	require.NoError(t, err)
	pageURL, _ := url.Parse("https://www.example.com/de/c/shoes")
	doc := parseDoc(t, `<html><head><script type="application/ld+json">{"@type":"BreadcrumbList","itemListElement":[{"position":1,"name":"Home"}]}</script></head><body><main><h1>Shoes</h1><span data-testid="page-size">24</span>
<div data-testid="product-tile"><a href="/p/1">1</a></div><div data-testid="product-tile">no link</div></main></body></html>`)
	assert.Equal(t, []string{
		"1 × [data-testid=product-tile]:not(:has(a[href])), at most 0",
		"2 × [data-testid=product-tile], the page declares 24",
	}, messages(plp.CheckDocument(doc, pageURL).Findings))
}

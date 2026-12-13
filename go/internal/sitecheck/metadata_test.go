package sitecheck

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const metadataExample = "../../../docs/seo-metadata.checks.yaml"

type metaPage struct {
	url, title, description, ogType, locale, alternate, h1, body string
	jsonld                                                       string
}

func (p metaPage) html() string {
	host := "https://www.example.com"
	lang, _, _ := strings.Cut(strings.TrimPrefix(p.url, host+"/"), "/")
	return fmt.Sprintf(`<html lang="%[1]s"><head>
<title>%[2]s</title>
<meta name="description" content="%[3]s">
<link rel="canonical" href="%[4]s">
<link rel="alternate" hreflang="en-CH" href="%[5]s/en/">
<link rel="alternate" hreflang="de-CH" href="%[5]s/de/">
<link rel="alternate" hreflang="x-default" href="%[5]s/en/">
<meta property="og:title" content="%[2]s">
<meta property="og:description" content="%[3]s">
<meta property="og:url" content="%[4]s">
<meta property="og:type" content="%[6]s">
<meta property="og:locale" content="%[7]s">
<meta property="og:locale:alternate" content="%[8]s">
<meta property="og:image" content="https://cdn.example.com/default.jpg">
<meta property="og:image:width" content="1200">
<meta property="og:image:height" content="630">
<meta name="twitter:card" content="summary_large_image">
%[9]s</head><body><h1>%[10]s</h1>%[11]s</body></html>`,
		lang, p.title, p.description, p.url, host, p.ogType, p.locale, p.alternate, p.jsonld, p.h1, p.body)
}

var (
	homeEN = metaPage{
		url: "https://www.example.com/en/", title: "Example - Your Department Store | Online",
		description: "Discover Example online ✓ Fashion, home, electronics ✓ Order now or shop in store.",
		ogType:      "website", locale: "en_CH", alternate: "de_CH", h1: "Welcome",
	}
	categoryEN = metaPage{
		url: "https://www.example.com/en/c/shoes-women", title: "Shop Shoes for Women Online | Example",
		description: "Discover Shoes for Women at Example online ✓ Wide selection ✓ Top brands ✓ Order easily or pick up in store.",
		ogType:      "website", locale: "en_CH", alternate: "de_CH", h1: "Shoes for Women",
	}
	categoryDE = metaPage{
		url: "https://www.example.com/de/c/schuhe-damen", title: "Schuhe für Damen online kaufen | Example",
		description: "Entdecke Schuhe für Damen bei Example online ✓ Grosse Auswahl ✓ Top Marken ✓ Einfach bestellen.",
		ogType:      "website", locale: "de_CH", alternate: "en_CH", h1: "Schuhe für Damen",
	}
	saleEN = metaPage{
		url: "https://www.example.com/en/sale/sweaters", title: "SALE: Sweaters for Women | Example",
		description: "Sweaters for Women on sale at Example ✓ Reduced prices ✓ While stocks last ✓ Order online.",
		ogType:      "website", locale: "en_CH", alternate: "de_CH", h1: "Sweaters for Women",
	}
	guideEN = metaPage{
		url: "https://www.example.com/en/guide/winter-boots", title: "How to choose winter boots | Example",
		description: "How to choose winter boots ✓ Tips & inspiration ✓ Discover matching products at Example.",
		ogType:      "article", locale: "en_CH", alternate: "de_CH", h1: "How to choose winter boots",
	}
	serviceEN = metaPage{
		url: "https://www.example.com/en/service/returns", title: "Returns | Example",
		description: "Returns ✓ Free returns within 30 days ✓ Everything about Example.",
		ogType:      "article", locale: "en_CH", alternate: "de_CH", h1: "Returns",
	}
	productEN = metaPage{
		url: "https://www.example.com/en/p/123", title: "Buy Nike Air Max 90 in White | Example",
		description: "Buy Nike Air Max 90 in White at Example online ✓ Fast delivery ✓ Easy returns ✓ Wide range of brands.",
		ogType:      "product", locale: "en_CH", alternate: "de_CH", h1: "Air Max 90",
		jsonld: `<script type="application/ld+json">{"@type":"Product","name":"Air Max 90","offers":{"@type":"Offer","price":129.90,"priceCurrency":"CHF","availability":"https://schema.org/InStock"}}</script>
<meta property="product:price:amount" content="129.90">
<meta property="product:price:currency" content="CHF">
<meta property="product:availability" content="in stock">
`,
		body: `<span data-testid="brand">Nike</span><span data-testid="name">Air Max 90</span><span data-testid="variant">White</span><span data-testid="price">CHF 129.90</span><img data-testid="main-image" src="https://cdn.example.com/default.jpg">`,
	}
)

func failedRules(t *testing.T, r *Rules, url, html string) []string {
	t.Helper()
	var ids []string
	for _, f := range r.CheckDocument(parseDoc(t, html), mustURL(t, url)).Findings {
		if !slices.Contains(ids, f.Rule) {
			ids = append(ids, f.Rule)
		}
	}
	slices.Sort(ids)
	return ids
}

func TestMetadataExample(t *testing.T) {
	r, err := LoadFile(metadataExample)
	require.NoError(t, err)

	ids := make([]string, 0, len(r.Active()))
	for _, rule := range r.Active() {
		ids = append(ids, rule.ID)
	}
	want := []string{
		"title-is-well-formed", "title-category-en", "title-category-de", "title-sale-en", "title-product-en",
		"title-guide-en", "titles-are-unique", "home-title-is-maintained", "description-is-well-formed",
		"description-category-en", "no-keywords-tag", "og-title-is-title", "og-description-is-description",
		"og-url-is-canonical", "og-type-product", "og-type-website", "og-locale-en", "og-locale-de",
		"og-locales-are-hreflang", "og-image-present", "og-image-is-absolute", "og-image-width-is-1200",
		"og-image-loads", "og-image-has-declared-size", "product-og-image-is-main-image",
		"product-price-is-consistent", "product-availability-is-consistent", "card-is-large-image",
		"card-title-is-og-title", "card-description-is-og-description", "card-image-is-og-image",
		"tags-are-in-the-raw-html",
	}
	assert.ElementsMatch(t, want, ids)
}

func TestMetadataCleanPagesPass(t *testing.T) {
	r, err := LoadFile(metadataExample)
	require.NoError(t, err)
	for name, p := range map[string]metaPage{
		"home": homeEN, "category en": categoryEN, "category de": categoryDE, "sale": saleEN,
		"guide": guideEN, "service": serviceEN, "product": productEN,
	} {
		assert.Empty(t, failedRules(t, r, p.url, p.html()), name)
	}
}

func TestMetadataCleanPagesRunTheirRules(t *testing.T) {
	r, err := LoadFile(metadataExample)
	require.NoError(t, err)
	ran := func(p metaPage) []string { return r.CheckDocument(parseDoc(t, p.html()), mustURL(t, p.url)).Ran }
	assert.Contains(t, ran(productEN), "title-product-en")
	assert.Contains(t, ran(productEN), "product-price-is-consistent")
	assert.NotContains(t, ran(categoryEN), "title-product-en")
	assert.Contains(t, ran(homeEN), "home-title-is-maintained")
	assert.NotContains(t, ran(homeEN), "title-is-well-formed")
	assert.NotContains(t, ran(categoryEN), "card-title-is-og-title", "no twitter:title, nothing to compare")
}

func TestMetadataMutations(t *testing.T) {
	r, err := LoadFile(metadataExample)
	require.NoError(t, err)

	replace := func(old, replacement string) func(string) string {
		return func(s string) string {
			require.Contains(t, s, old)
			return strings.ReplaceAll(s, old, replacement)
		}
	}
	for name, tc := range map[string]struct {
		page   metaPage
		mutate func(string) string
		want   []string
	}{
		"title with undefined":       {serviceEN, replace("Returns | Example", "undefined | Example"), []string{"title-is-well-formed"}},
		"title over 60 characters":   {serviceEN, replace("Returns | Example", strings.Repeat("Returns ", 8)+"| Example"), []string{"title-is-well-formed"}},
		"title without the suffix":   {serviceEN, replace("Returns | Example", "Returns"), []string{"title-is-well-formed"}},
		"title doubled separator":    {serviceEN, replace("Returns | Example", "Returns | | Example"), []string{"title-is-well-formed"}},
		"title one word off":         {categoryEN, replace("Shop Shoes", "Buy Shoes"), []string{"title-category-en"}},
		"title cut although it fits": {categoryEN, replace("Shop Shoes for Women Online | Example", "Shop Shoes for Wom Online | Example"), []string{"title-category-en"}},
		"title variant twice":        {productEN, replace("Buy Nike Air Max 90 in White", "Buy Nike Air Max 90 White in White"), []string{"title-product-en"}},
		"description over 155": {serviceEN, replace("Free returns within 30 days ✓ Everything about Example.",
			"Free returns "+strings.Repeat("within 30 days ", 12)+"✓ Everything about Example."), []string{"description-is-well-formed"}},
		"first USP after 120": {serviceEN, replace("Returns ✓ Free returns within 30 days ✓ Everything about Example.",
			strings.Repeat("Returns ", 15)+"✓ Free returns ✓ more"), []string{"description-is-well-formed"}},
		"category description drops no USP": {categoryEN, replace(" ✓ Top brands", ""), []string{"description-category-en"}},
		"keywords tag":                      {categoryEN, replace("</head>", `<meta name="keywords" content="shoes"></head>`), []string{"no-keywords-tag"}},
		"og:title differs":                  {categoryEN, replace(`<meta property="og:title" content="Shop`, `<meta property="og:title" content="Buy`), []string{"og-title-is-title"}},
		"og:description differs":            {categoryEN, replace(`<meta property="og:description" content="Discover`, `<meta property="og:description" content="Find`), []string{"og-description-is-description"}},
		"og:url elsewhere":                  {categoryEN, replace(`<meta property="og:url" content="https://www.example.com/en/c/shoes-women"`, `<meta property="og:url" content="https://www.example.com/en/c/shoes"`), []string{"og-url-is-canonical"}},
		"og:type website on a product":      {productEN, replace(`content="product"`, `content="website"`), []string{"og-type-product"}},
		"og:locale of the other language": {categoryEN, replace(`<meta property="og:locale" content="en_CH">`, `<meta property="og:locale" content="de_CH">`),
			[]string{"og-locale-en", "og-locales-are-hreflang"}},
		"og:locale:alternate missing": {categoryEN, replace(`<meta property="og:locale:alternate" content="de_CH">`, ``), []string{"og-locales-are-hreflang"}},
		"og:image missing":            {categoryEN, replace(`<meta property="og:image" content="https://cdn.example.com/default.jpg">`, ``), []string{"og-image-is-absolute", "og-image-present"}},
		"og:image relative":           {categoryEN, replace(`<meta property="og:image" content="https://cdn.example.com/default.jpg">`, `<meta property="og:image" content="/default.jpg">`), []string{"og-image-is-absolute"}},
		"og:image:width 800":          {categoryEN, replace(`og:image:width" content="1200"`, `og:image:width" content="800"`), []string{"og-image-width-is-1200"}},
		"og:image is not the main image": {productEN, replace(`data-testid="main-image" src="https://cdn.example.com/default.jpg"`, `data-testid="main-image" src="https://cdn.example.com/p/123.jpg"`),
			[]string{"product-og-image-is-main-image"}},
		"card is summary":          {categoryEN, replace(`content="summary_large_image"`, `content="summary"`), []string{"card-is-large-image"}},
		"card title differs":       {categoryEN, replace("</head>", `<meta name="twitter:title" content="Other"></head>`), []string{"card-title-is-og-title"}},
		"card image differs":       {categoryEN, replace("</head>", `<meta name="twitter:image" content="https://cdn.example.com/other.jpg"></head>`), []string{"card-image-is-og-image"}},
		"price in og differs":      {productEN, replace(`product:price:amount" content="129.90"`, `product:price:amount" content="119.90"`), []string{"product-price-is-consistent"}},
		"price in json-ld differs": {productEN, replace(`"price":129.90`, `"price":119.90`), []string{"product-price-is-consistent"}},
		"price displayed differs":  {productEN, replace("CHF 129.90", "CHF 139.90"), []string{"product-price-is-consistent"}},
		"out of stock in json-ld":  {productEN, replace("schema.org/InStock", "schema.org/OutOfStock"), []string{"product-availability-is-consistent"}},
		"home title changed": {homeEN, replace("Example - Your Department Store | Online", "Example - Something else | Online"),
			[]string{"home-title-is-maintained"}},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, failedRules(t, r, tc.page.url, tc.mutate(tc.page.html())))
		})
	}
}

func TestMetadataUrlNormalizeAcceptsEquivalentOGURL(t *testing.T) {
	r, err := LoadFile(metadataExample)
	require.NoError(t, err)
	html := strings.ReplaceAll(productEN.html(), `property="og:url" content="https://www.example.com/en/p/123"`, `property="og:url" content="HTTPS://WWW.example.com:443/en/p/123"`)
	assert.Empty(t, failedRules(t, r, productEN.url, html))
}

func TestMetadataTitlesAreUnique(t *testing.T) {
	r, err := LoadFile(metadataExample)
	require.NoError(t, err)
	pages := make([]PageValues, 0, 3)
	for _, url := range []string{"https://www.example.com/en/c/a", "https://www.example.com/en/c/b", "https://www.example.com/de/c/a"} {
		p := categoryEN
		p.url = url
		pages = append(pages, PageValues{Page: url, Values: r.CollectCrossPage(parseDoc(t, p.html()), mustURL(t, url))})
	}
	got := r.CheckCrossPage(pages)
	assert.Len(t, got["https://www.example.com/en/c/a"].Findings, 1)
	assert.Len(t, got["https://www.example.com/en/c/b"].Findings, 1)
	assert.Empty(t, got["https://www.example.com/de/c/a"].Findings)
	assert.Contains(t, got["https://www.example.com/de/c/a"].Ran, "titles-are-unique")
}

func TestMetadataNoindexPagesAreLeftOutOfUniqueness(t *testing.T) {
	r, err := LoadFile(metadataExample)
	require.NoError(t, err)
	noindex := strings.ReplaceAll(categoryEN.html(), "</head>", `<meta name="robots" content="noindex,follow"></head>`)
	assert.Empty(t, r.CollectCrossPage(parseDoc(t, noindex), mustURL(t, "https://www.example.com/en/c/b")))
}

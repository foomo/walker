package sitecheck

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCanonicalNumber(t *testing.T) {
	for in, want := range map[string]string{
		"1.299,00 €":     "1299",
		"CHF 1'299.50":   "1299.5",
		"1,299.00":       "1299",
		"19,90":          "19.9",
		"19.90":          "19.9",
		"1.299":          "1299",
		"0.125":          "0.125",
		"12 345,6":       "12345.6",
		"1.234.567":      "1234567",
		"ab 7 cd":        "7",
		"from 4,5 stars": "4.5",
	} {
		got, ok := canonicalNumber(in)
		assert.True(t, ok, in)
		assert.Equal(t, want, got, in)
	}
	_, ok := canonicalNumber("free")
	assert.False(t, ok)
}

func TestLintContentRules(t *testing.T) {
	for name, tc := range map[string]struct{ rule, want string }{
		"equal one source":     {"{id: a, type: equal, sources: [{select: h1, text: true}]}", "at least 2 sources"},
		"two modes":            {"{id: a, type: equal, sources: [{select: h1, text: true, attr: x}, {select: h2, text: true}]}", "exactly one of"},
		"no selector":          {"{id: a, type: equal, sources: [{text: true}, {select: h2, text: true}]}", "selector"},
		"in-type without ld":   {"{id: a, type: equal, sources: [{select: h1, text: true, in-type: [Product]}, {select: h2, text: true}]}", "in-type"},
		"bad normalize":        {"{id: a, type: equal, normalize: shout, sources: [{select: h1, text: true}, {select: h2, text: true}]}", "unknown normalize"},
		"bad value regex":      {"{id: a, type: equal, sources: [{select: h1, text: true, regex: '('}, {select: h2, text: true}]}", "regex"},
		"oracle without file":  {"{id: a, type: oracle, field: price, sources: [{select: h1, text: true}]}", "oracle or an oracle-file"},
		"count nothing":        {"{id: a, type: count, select: [li]}", "one of count, min, max, declared"},
		"count no select":      {"{id: a, type: count, min: 1}", "select is required"},
		"count min above max":  {"{id: a, type: count, select: [li], min: 3, max: 1}", "min is above max"},
		"count expect":         {"{id: a, type: count, select: [li], min: 1, expect: [bigger]}", "equal or at-most"},
		"noscript no source":   {"{id: a, type: noscript}", "at least 1 sources"},
		"jsonld profile":       {"{id: a, type: jsonld, profile: nice}", "unknown profile"},
		"linked no match":      {"{id: a, type: linked-from}", "match is required"},
		"linked bad group ref": {"{id: a, type: linked-from, match: '^/x$', from: '$1'}", "capture group"},
		"parity no variants":   {"{id: a, type: parity}", "variants is required"},
		"parity dup variant":   {"{id: a, type: parity, variants: [{name: x, agent: a}, {name: x, agent: b}]}", "duplicate variant"},
		"parity empty variant": {"{id: a, type: parity, variants: [{name: x}]}", "agent or headers"},
		"parity compare":       {"{id: a, type: parity, compare: bytes, variants: [{name: x, agent: a}]}", "unknown compare"},
		"parity strip":         {"{id: a, type: parity, strip: ['('], variants: [{name: x, agent: a}]}", "regex"},
		"rendered expect":      {"{id: a, type: rendered, expect: [mostly], sources: [{select: h1, text: true}]}", "same or count"},
		"rendered sample":      {"{id: a, type: rendered, sample: -1, sources: [{select: h1, text: true}]}", "sample"},
		"reference text":       {"{id: a, type: reference, forbid-url: x, sources: [{select: h1, text: true}]}", "not for reference"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte("rules:\n  - " + tc.rule + "\n"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

const pdp = `<html><head>
<script type="application/ld+json">{"@context":"https://schema.org","@type":"Product","name":"Shoe","offers":{"@type":"Offer","price":1299.5,"priceCurrency":"CHF","availability":"https://schema.org/InStock"}}</script>
</head><body><h1>Shoe</h1><span class="price">CHF 1'299.50</span><span class="avail">In stock</span></body></html>`

func TestEqual(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: price-matches
    type: equal
    normalize: number
    sources:
      - {jsonld: [price], in-type: [Product]}
      - {select: .price, text: true}
`)
	assert.Empty(t, evaluateDocument(t, r, "https://x/p/1", pdp))
	changed := `<script type="application/ld+json">{"@type":"Product","offers":{"price":12}}</script><span class="price">CHF 15.00</span>`
	assert.Equal(t, []string{`jsonld price of Product is "12" but .price text is "15"`}, messages(evaluateDocument(t, r, "https://x/p/1", changed)))
	assert.Equal(t, []string{".price text: no value found"}, messages(evaluateDocument(t, r, "https://x/p/1", `<script type="application/ld+json">{"@type":"Product","offers":{"price":12}}</script>`)))

	optional := mustLoad(t, `
rules:
  - id: price-matches
    type: equal
    optional: true
    sources:
      - {jsonld: [price]}
      - {select: .price, text: true}
`)
	doc := page(t, "<p>none</p>")
	u, _ := url.Parse("https://x/")
	out := optional.CheckDocument(doc, u)
	assert.Empty(t, out.Findings)
	assert.Empty(t, out.Ran, "a rule without values did not run")
}

func TestEqual_InTypeIgnoresOtherEntities(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: price-matches
    type: equal
    normalize: number
    sources:
      - {jsonld: [price], in-type: [Product]}
      - {select: .price, text: true}
`)
	html := `<script type="application/ld+json">{"@graph":[{"@type":"Product","offers":{"price":10}},{"@type":"Offer","price":99}]}</script><b class="price">10,00 €</b>`
	assert.Empty(t, evaluateDocument(t, r, "https://x/p/1", html))
}

func TestOracle(t *testing.T) {
	r := mustLoad(t, `
oracle:
  /p/1: {price: 1299.5, description: "Light and strong"}
  https://x/p/2?v=1: {price: "12,00"}
rules:
  - id: price-is-catalogue
    type: oracle
    field: price
    normalize: number
    sources: [{select: .price, text: true}]
  - id: description-is-full
    type: oracle
    field: description
    expect: contains
    sources: [{select: .desc, text: true}]
`)
	good := `<b class="price">CHF 1'299.50</b><p class="desc">Light and strong, made in Italy</p>`
	assert.Empty(t, evaluateDocument(t, r, "https://x/p/1", good))
	assert.Equal(t, []string{
		`.price text is "10" but the price of the oracle is "1299.5"`,
		`.desc text does not contain the description of the oracle: "Light and strong"`,
	}, messages(evaluateDocument(t, r, "https://x/p/1/", `<b class="price">10</b><p class="desc">Light and</p>`)))
	assert.Empty(t, evaluateDocument(t, r, "https://x/p/2?v=1", `<b class="price">12</b>`), "full url with query")
	assert.Equal(t, []string{`.price text is "13" but the price of the oracle is "12"`}, messages(evaluateDocument(t, r, "https://x/p/2?v=1", `<b class="price">13</b>`)))

	doc := page(t, `<b class="price">1</b>`)
	u, _ := url.Parse("https://x/p/unknown")
	assert.Empty(t, r.CheckDocument(doc, u).Ran, "a page the oracle does not know is not checked")
}

func TestOracleFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "oracle.yaml", "/p/1: {price: 5}\n")
	writeFile(t, dir, "checks.yaml", `
oracle-file: oracle.yaml
rules:
  - id: price
    type: oracle
    field: price
    sources: [{select: .price, text: true}]
`)
	r, err := LoadFile(dir + "/checks.yaml")
	require.NoError(t, err)
	assert.Equal(t, []string{`.price text is "6" but the price of the oracle is "5"`}, messages(evaluateDocument(t, r, "https://x/p/1", `<b class="price">6</b>`)))

	writeFile(t, dir, "missing.yaml", "oracle-file: nope.yaml\nrules:\n  - {id: a, type: oracle, field: f, sources: [{select: h1, text: true}]}\n")
	_, err = LoadFile(dir + "/missing.yaml")
	assert.ErrorContains(t, err, "oracle-file")
}

func TestCount(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: tiles
    type: count
    select: ['li.tile a[href]', 'li.promo a[href]']
    min: 1
    declared: {select: .total, text: true, regex: '(\d+) results'}
    expect: [at-most]
  - id: exact
    type: count
    select: ['li.tile']
    declared: {select: .total, text: true, regex: '(\d+) results'}
`)
	html := func(n int, declared string) string {
		s := `<p class="total">` + declared + `</p><ul>`
		var sSb186 strings.Builder
		for range n {
			sSb186.WriteString(`<li class="tile"><a href="/p/1">x</a></li>`)
		}
		s += sSb186.String()
		return s + `</ul>`
	}
	assert.Empty(t, messages(evaluateDocument(t, r, "https://x/c", html(3, "3 results"))))
	assert.Equal(t, []string{"3 × li.tile a[href], li.promo a[href], the page declares 2 at most", `3 × li.tile, the page declares 2`},
		messages(evaluateDocument(t, r, "https://x/c", html(3, "2 results"))))
	assert.Equal(t, []string{"0 × li.tile a[href], li.promo a[href], at least 1", "no declared count at .total text", "no declared count at .total text"},
		messages(evaluateDocument(t, r, "https://x/c", `<p>nothing</p>`)))
	assert.Equal(t, []string{`1 × li.tile, the page declares 24`},
		messages(evaluateDocument(t, r, "https://x/c", html(1, "24 results"))), "at-most lets a page of a longer listing pass")
}

func TestCount_FixedNumbers(t *testing.T) {
	r := mustLoad(t, "rules:\n  - {id: h1, type: count, select: [h1], count: 1}\n  - {id: few, type: count, select: [li], max: 2}\n")
	assert.Empty(t, evaluateDocument(t, r, "https://x/", "<h1>a</h1><li>1</li>"))
	assert.Equal(t, []string{"2 × h1, want 1", "3 × li, at most 2"}, messages(evaluateDocument(t, r, "https://x/", "<h1>a</h1><h1>b</h1><li>1</li><li>2</li><li>3</li>")))
}

func TestNoscript(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: no-noscript-only
    type: noscript
    sources:
      - {select: 'a[href]', attr: href}
      - {select: 'img', attr: src}
      - {select: 'h1', text: true}
`)
	ok := `<h1>Title</h1><a href="/a">a</a><img src="/i.jpg"><noscript><img src="/i.jpg"><a href="/a">a</a></noscript>`
	assert.Empty(t, evaluateDocument(t, r, "https://x/", ok), "the same value outside is fine")
	bad := `<img data-src="/real.jpg"><noscript><img src="/real.jpg"><h1> Hidden  title </h1><a href="/only">x</a><a href="/only">y</a></noscript>`
	assert.Equal(t, []string{
		`a[href] href "/only" exists only inside <noscript>`,
		`img src "/real.jpg" exists only inside <noscript>`,
		`h1 text "Hidden title" exists only inside <noscript>`,
	}, messages(evaluateDocument(t, r, "https://x/", bad)))
}

func TestJSONLD(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: ld
    type: jsonld
    profile: rich-results
    types: [Product, BreadcrumbList]
    require:
      Product: [brand.name]
`)
	good := `<script type="application/ld+json">[{"@type":"Product","name":"Shoe","brand":{"name":"B"},"offers":[{"price":1,"priceCurrency":"CHF","availability":"https://schema.org/InStock"}]},
{"@type":"BreadcrumbList","itemListElement":[{"position":1,"name":"Home"}]}]</script>`
	assert.Empty(t, evaluateDocument(t, r, "https://x/p/1", good))

	bad := `<script type="application/ld+json">{"@type":"Product","name":"Shoe","offers":{"price":1}}</script><script type="application/ld+json">{oops</script>`
	assert.Equal(t, []string{
		"JSON-LD block 2 is not valid JSON: invalid character 'o' looking for beginning of object key string",
		"no BreadcrumbList in the JSON-LD",
		"Product (JSON-LD block 1): offers.priceCurrency is missing",
		"Product (JSON-LD block 1): offers.availability is missing",
		"Product (JSON-LD block 1): brand.name is missing",
	}, messages(evaluateDocument(t, r, "https://x/p/1", bad)))
}

func TestJSONLD_Conflicts(t *testing.T) {
	r := mustLoad(t, "rules:\n  - {id: ld, type: jsonld}\n")
	conflict := `<script type="application/ld+json">{"@type":"Product","name":"A","offers":{"price":10}}</script>
<script type="application/ld+json">{"@graph":[{"@type":["Thing","Product"],"name":"A","offers":{"price":12}}]}</script>`
	assert.Equal(t, []string{"Product: JSON-LD blocks 1 and 2 disagree on offers"}, messages(evaluateDocument(t, r, "https://x/p/1", conflict)))

	same := `<script type="application/ld+json">{"@type":"Product","name":"A"}</script><script type="application/ld+json">{"@type":"Product","name":"A"}</script>`
	assert.Empty(t, evaluateDocument(t, r, "https://x/p/1", same), "identical duplicates do not disagree")

	other := `<script type="application/ld+json">{"@type":"Product","@id":"#a","name":"A"}</script><script type="application/ld+json">{"@type":"Product","@id":"#b","name":"B"}</script>`
	assert.Empty(t, evaluateDocument(t, r, "https://x/p/1", other), "different @id are different products")
}

func TestCheckLinkedFrom(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: facet-linked-from-parent
    type: linked-from
    match: '^(https://x/c/[^/?]+)/f/[^/?]+$'
    from: '${1}'
  - id: reachable
    type: linked-from
    match: '^https://x/b/'
`)
	doc := page(t, `<a href="/c/shoes/f/red">r</a><a href="/b/one">b</a><noscript><a href="/c/shoes/f/blue">b</a></noscript>`)
	u, _ := url.Parse("https://x/c/shoes")
	sets := r.CollectLinkSets(doc, u)
	require.Len(t, sets, 2)
	assert.Equal(t, []string{"https://x/b/one", "https://x/c/shoes/f/red"}, sets[0].URLs)

	pages := []PageLinks{
		{Page: "https://x/c/shoes", Sets: sets},
		{Page: "https://x/c/shoes/f/red"},
		{Page: "https://x/c/shoes/f/blue"},
		{Page: "https://x/c/bags/f/red"},
		{Page: "https://x/b/one"},
		{Page: "https://x/b/two"},
	}
	out := r.CheckLinkedFrom(pages)
	assert.Empty(t, out["https://x/c/shoes/f/red"].Findings)
	assert.Equal(t, []string{"facet-linked-from-parent"}, out["https://x/c/shoes/f/red"].Ran)
	assert.Equal(t, []string{"not linked from https://x/c/shoes"}, messages(out["https://x/c/shoes/f/blue"].Findings), "a link only in noscript is no link")
	assert.Equal(t, []string{"its parent https://x/c/bags is not part of the run, the link cannot be checked"}, messages(out["https://x/c/bags/f/red"].Findings))
	assert.Empty(t, out["https://x/b/one"].Findings)
	assert.Equal(t, []string{"no other page of the run links to it"}, messages(out["https://x/b/two"].Findings))
	assert.NotContains(t, out, "https://x/c/shoes")
}

func TestSelectPages(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: p
    type: parity
    when: {url: '^https://x/(?:de|fr)/'}
    group-by: '^https://x/(?:de|fr)/(p|c)/'
    sample: 1
    variants: [{name: bot, agent: GPTBot}]
`)
	got := r.SelectPages("parity", []string{"https://x/de/p/2", "https://x/fr/p/1", "https://x/de/c/1", "https://x/it/p/9", "https://x/de/other"})
	urls := make([]string, 0, len(got))
	for _, g := range got {
		urls = append(urls, g.URL)
	}
	assert.Equal(t, []string{"https://x/de/c/1", "https://x/de/p/2"}, urls)
	assert.Empty(t, r.SelectPages("rendered", []string{"https://x/de/p/2"}))
}

func TestCheckParity(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: parity
    type: parity
    strip: ['nonce="[^"]*"', '<!--.*?-->']
    variants:
      - {name: googlebot, agent: Googlebot}
      - {name: gptbot, agent: GPTBot}
      - {name: broken, agent: X}
`)
	target := r.SelectPages("parity", []string{"https://x/p/1"})[0]
	body := func(s string) []byte { return []byte(s) }
	base := VariantResponse{Status: 200, Body: body(`<html><script nonce="a">x()</script><h1>Shoe</h1>  <!-- t=1 --></html>`)}
	got := target.CheckParity(base, map[string]VariantResponse{
		"googlebot": {Status: 200, Body: body(`<html><script nonce="b">x()</script><h1>Shoe</h1></html>`)},
		"gptbot":    {Status: 200, Body: body(`<html><script nonce="c">x()</script><h1>Other</h1></html>`)},
		"broken":    {Err: errors.New("boom")},
	})
	require.Len(t, got, 2)
	assert.Contains(t, got[0].Message, "variant gptbot: content differs from the default request, at character")
	assert.Contains(t, got[0].Message, "Other")
	assert.Equal(t, "variant broken: request failed: boom", got[1].Message)

	status := target.CheckParity(base, map[string]VariantResponse{"googlebot": {Status: 403}})
	assert.Equal(t, []string{"variant googlebot: status 403, the default request got 200"}, messages(status))
}

func TestCheckParity_TextCompare(t *testing.T) {
	r := mustLoad(t, "rules:\n  - {id: parity, type: parity, compare: text, variants: [{name: bot, agent: B}]}\n")
	target := r.SelectPages("parity", []string{"https://x/"})[0]
	a := VariantResponse{Status: 200, Body: []byte(`<html><head><script>var a=1</script></head><body><p>Hi</p></body></html>`)}
	b := VariantResponse{Status: 200, Body: []byte(`<html><head><script>var a=2;extra()</script><style>x{}</style></head><body><p>Hi</p></body></html>`)}
	assert.Empty(t, target.CheckParity(a, map[string]VariantResponse{"bot": b}), "scripts and styles are not content")
}

func TestCheckRendered(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: hydration
    type: rendered
    sources:
      - {select: .price, text: true, normalize: number}
      - {select: 'a.tile', attr: href}
  - id: tile-count
    type: rendered
    expect: [count]
    sources: [{select: 'a.tile', attr: href}]
`)
	targets := r.SelectPages("rendered", []string{"https://x/c"})
	require.Len(t, targets, 2)
	raw := page(t, `<b class="price">0,00</b><a class="tile" href="/p/1">1</a><a class="tile" href="/p/2">2</a>`)
	same := page(t, `<b class="price">0.00</b><a class="tile" href="/p/2">2</a><a class="tile" href="/p/1">1</a>`)
	assert.Empty(t, targets[0].CheckRendered(raw, same))

	hydrated := page(t, `<b class="price">19.90</b><a class="tile" href="/p/1">1</a><a class="tile" href="/p/2">2</a><a class="tile" href="/p/3">3</a>`)
	assert.Equal(t, []string{
		".price text: only exists after rendering: \"19.9\"",
		".price text: in the raw html but not after rendering: \"0\"",
		"a.tile href: only exists after rendering: \"/p/3\"",
	}, messages(targets[0].CheckRendered(raw, hydrated)))
	assert.Equal(t, []string{"a.tile href: 2 in the raw html, 3 after rendering"}, messages(targets[1].CheckRendered(raw, hydrated)))
	assert.True(t, r.NeedsRenderer())
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
}

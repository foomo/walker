package sitecheck

import (
	"strings"
	"testing"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
)

func get(url string) NetworkRequest { return NetworkRequest{URL: url, Cache: "none", Status: 200} }

func TestCheckVitals_AllowedOrigins(t *testing.T) {
	rule := targetOf(t, "web-vitals", "    allow-origins: [www.example.com, '*.example.com', 'https://cdn.partner.net', 'localhost']\n")
	run := Metrics{Requests: []NetworkRequest{
		get("https://www.example.com/"),
		get("https://static.example.com/a.js"),
		get("https://cdn.partner.net/lib.js"),
		get("https://tracker.example.org/t.js"),
		get("https://tracker.example.org/pixel.gif"),
		get("http://cdn.partner.net/insecure.js"),
		get("http://localhost:3000/x"),
	}}
	assert.Equal(t, []string{
		"request to origin http://cdn.partner.net, which is not in allow-origins (1 request, first http://cdn.partner.net/insecure.js)",
		"request to origin https://tracker.example.org, which is not in allow-origins (2 requests, first https://tracker.example.org/t.js)",
	}, messages(rule.CheckVitals([]Metrics{run})))
}

func TestCheckVitals_AllowedOriginsAcrossRunsAndIgnore(t *testing.T) {
	rule := targetOf(t, "web-vitals", "    allow-origins: [www.example.com]\n    ignore: ['https://tag.example.org/ignored']\n    runs: 2\n")
	runs := []Metrics{
		{Requests: []NetworkRequest{get("https://www.example.com/"), get("https://tag.example.org/ignored/x.js")}},
		{Requests: []NetworkRequest{get("https://www.example.com/"), get("https://late.example.org/injected.js")}},
	}
	assert.Equal(t, []string{"request to origin https://late.example.org, which is not in allow-origins (1 request, first https://late.example.org/injected.js)"},
		messages(rule.CheckVitals(runs)), "an origin that a single run reached counts, ignored urls do not")
}

func TestCheckVitals_DuplicateDownloads(t *testing.T) {
	none := targetOf(t, "web-vitals", "    max-duplicate-downloads: 0\n")
	preload := get("https://x/font.woff2")
	preload.Preload = true
	run := Metrics{Requests: []NetworkRequest{
		preload,
		get("https://x/font.woff2"),
		get("https://x/app.js"),
		{URL: "https://x/app.js", Cache: "memory", Status: 200},
		get("https://x/once.png"),
	}}
	assert.Equal(t, []string{"https://x/font.woff2 was downloaded 2 times"}, messages(none.CheckVitals([]Metrics{run})))

	one := targetOf(t, "web-vitals", "    max-duplicate-downloads: 1\n")
	assert.Empty(t, one.CheckVitals([]Metrics{run}))

	ignored := targetOf(t, "web-vitals", "    max-duplicate-downloads: 0\n    ignore: ['https://x/font']\n")
	assert.Empty(t, ignored.CheckVitals([]Metrics{run}))
}

func TestCheckVitals_LCPElementIsThePreloadedImage(t *testing.T) {
	rule := targetOf(t, "web-vitals", "    lcp-element: {preloaded: true}\n")
	preloaded := get("https://x/hero.jpg")
	preloaded.Preload = true
	other := get("https://x/other.jpg")
	other.Preload = true
	lcp := func(snippet string) *vo.VitalsElement {
		return &vo.VitalsElement{Tag: "img", Selector: "main > img", Snippet: snippet}
	}

	assert.Empty(t, rule.CheckVitals([]Metrics{{LCPElement: lcp(`<img class="hero" src="https://x/hero.jpg" srcset="a 1x">`), Requests: []NetworkRequest{preloaded, other}}}))

	assert.Equal(t, []string{"LCP image https://x/hero.jpg is not preloaded (preloaded: https://x/other.jpg)"},
		messages(rule.CheckVitals([]Metrics{{LCPElement: lcp(`<img src="https://x/hero.jpg">`), Requests: []NetworkRequest{other}}})))
	assert.Equal(t, []string{"LCP image https://x/hero.jpg is not preloaded (nothing is preloaded)"},
		messages(rule.CheckVitals([]Metrics{{LCPElement: lcp(`<img src="https://x/hero.jpg">`), Requests: []NetworkRequest{get("https://x/hero.jpg")}}})),
		"a request that no link preload made is not a preload")
	assert.Equal(t, []string{"LCP element main > img has no src, it is not an image that a preload can serve"},
		messages(rule.CheckVitals([]Metrics{{LCPElement: lcp(`<img data-src="https://x/hero.jpg">`), Requests: []NetworkRequest{preloaded}}})))
}

func TestCheckVitals_LCPImageCutByLighthouseMatchesByPrefix(t *testing.T) {
	rule := targetOf(t, "web-vitals", "    lcp-element: {preloaded: true}\n")
	long := "https://x/_next/image?url=%2F_next%2Fstatic%2Fmedia%2Fhero.0a1b2c3d.jpg&w=1920&q=75"
	preloaded := get(long)
	preloaded.Preload = true
	cut := long[:75] + "…"
	escaped := strings.ReplaceAll(cut, "&", "&amp;")
	run := Metrics{LCPElement: &vo.VitalsElement{Tag: "img", Selector: "img", Snippet: `<img src="` + escaped + `" class="x">`}, Requests: []NetworkRequest{preloaded}}
	assert.Empty(t, rule.CheckVitals([]Metrics{run}))

	other := get("https://x/_next/image?url=%2Fother.jpg&w=1920&q=75")
	other.Preload = true
	run.Requests = []NetworkRequest{other}
	assert.Len(t, rule.CheckVitals([]Metrics{run}), 1)

	whole := get("https://x/a.jpg?x=1&y=2")
	whole.Preload = true
	run = Metrics{LCPElement: &vo.VitalsElement{Tag: "img", Selector: "img", Snippet: `<img src="https://x/a.jpg?x=1&amp;y=2">`}, Requests: []NetworkRequest{whole}}
	assert.Empty(t, rule.CheckVitals([]Metrics{run}), "the snippet is html, & is written &amp;")
}

func TestCheckVitals_NoNetworkLogIsAFinding(t *testing.T) {
	for _, body := range []string{"    allow-origins: [x.com]\n", "    max-duplicate-downloads: 0\n", "    lcp-element: {preloaded: true}\n"} {
		rule := targetOf(t, "web-vitals", body)
		run := Metrics{Missing: []string{"network-requests"}, LCPElement: &vo.VitalsElement{Tag: "img", Snippet: `<img src="https://x/a.jpg">`}}
		assert.Equal(t, []string{"lighthouse output has no network-requests audit"}, messages(rule.CheckVitals([]Metrics{run})), body)
	}
}

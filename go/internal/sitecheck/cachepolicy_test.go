package sitecheck

import (
	"net/url"
	"slices"
	"testing"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	htmlType = "Content-Type: text/html; charset=utf-8"
	jsonType = "Content-Type: application/json"
)

func TestCachePolicyExample(t *testing.T) {
	r, err := LoadFile("../../../docs/cache-policy.checks.yaml")
	require.NoError(t, err)

	tests := []struct {
		name string
		ev   vo.ResponseEvidence
		want []string
	}{
		{"html no-cache with validator", evidence(hop("https://www.example.com/", 200, htmlType, "Cache-Control: no-cache", `ETag: "a"`)), nil},
		{"html five minutes revalidated", evidence(hop("https://www.example.com/", 200, htmlType, "Cache-Control: max-age=300, must-revalidate", "Last-Modified: x")), nil},
		{"html an hour", evidence(hop("https://www.example.com/", 200, htmlType, "Cache-Control: max-age=3600", `ETag: "a"`)), []string{"html-max-age", "html-must-revalidate"}},
		{"html without validator", evidence(hop("https://www.example.com/", 200, htmlType, "Cache-Control: no-cache")), []string{"html-validator"}},
		{"html without cache-control", evidence(hop("https://www.example.com/", 200, htmlType, `ETag: "a"`)), []string{"html-max-age", "html-must-revalidate"}},
		{"immutable", evidence(hop("https://www.example.com/", 200, htmlType, "Cache-Control: no-cache, immutable", `ETag: "a"`)), []string{"no-immutable-page"}},
		{"year on an unversioned logo", evidence(hop("https://www.example.com/logo.png", 200, "Cache-Control: public, max-age=31536000")), []string{"long-ttl-page"}},
		{"year on a hashed logo", evidence(hop("https://www.example.com/logo.1a2b3c4d5e.png", 200, "Cache-Control: public, max-age=31536000")), nil},
		{"year on a version token", evidence(hop("https://www.example.com/logo.png?v=3", 200, "Cache-Control: public, max-age=31536000")), nil},
		{"a week on an unversioned logo", evidence(hop("https://www.example.com/logo.png", 200, "Cache-Control: public, max-age=604800")), nil},
		{"cdn ttl only", evidence(hop("https://www.example.com/logo.png", 200, "Cache-Control: public, s-maxage=31536000")), nil},
		{"third party is out of scope", evidence(hop("https://cdn.thirdparty.com/x.js", 200, "Cache-Control: public, max-age=31536000, immutable")), nil},
		{"sitemap an hour", evidence(hop("https://www.example.com/sitemap_index.xml", 200, "Cache-Control: max-age=3600")), nil},
		{"sitemap a year", evidence(hop("https://www.example.com/sitemap_index.xml", 200, "Cache-Control: max-age=31536000")), []string{"long-ttl-page", "sitemap-max-age"}},
		{"robots without cache-control", evidence(hop("https://www.example.com/robots.txt", 200)), []string{"sitemap-max-age"}},
		{"404 a minute", evidence(hop("https://www.example.com/x", 404, "Cache-Control: max-age=60")), nil},
		{"404 ten minutes", evidence(hop("https://www.example.com/x", 404, "Cache-Control: max-age=600")), []string{"error-404-max-age"}},
		{"410 without max-age", evidence(hop("https://www.example.com/x", 410, "Cache-Control: public")), []string{"error-410-max-age"}},
		{"308 a year", evidence(hop("https://www.example.com/old", 308, "Cache-Control: max-age=31536000"), hop("https://www.example.com/new", 200, htmlType, "Cache-Control: no-cache", `ETag: "a"`)), []string{"long-ttl-page", "redirect-308-max-age"}},
		{"308 an hour", evidence(hop("https://www.example.com/old", 308, "Cache-Control: max-age=3600"), hop("https://www.example.com/new", 200, htmlType, "Cache-Control: no-cache", `ETag: "a"`)), nil},
		{"split cache-control on html", evidence(hop("https://www.example.com/", 200, htmlType, "Cache-Control: public", "Cache-Control: max-age=60, must-revalidate", `ETag: "a"`)), nil},
		{"301 an hour", evidence(hop("https://www.example.com/old", 301, "Cache-Control: max-age=3600"), hop("https://www.example.com/new", 200, htmlType, "Cache-Control: no-cache", `ETag: "a"`)), nil},
		{"301 a day", evidence(hop("https://www.example.com/old", 301, "Cache-Control: max-age=86400"), hop("https://www.example.com/new", 200, htmlType, "Cache-Control: no-cache", `ETag: "a"`)), []string{"redirect-301-max-age"}},
		{"301 without cache-control", evidence(hop("https://www.example.com/old", 301), hop("https://www.example.com/new", 200, htmlType, "Cache-Control: no-cache", `ETag: "a"`)), []string{"redirect-301-max-age"}},
		{"json no-store", evidence(hop("https://www.example.com/api/cart", 200, jsonType, "Cache-Control: no-store")), nil},
		{"json half a minute with validator", evidence(hop("https://www.example.com/api/cart", 200, jsonType, "Cache-Control: max-age=30", "Last-Modified: x")), nil},
		{"json five minutes", evidence(hop("https://www.example.com/api/cart", 200, jsonType, "Cache-Control: max-age=300", `ETag: "a"`)), []string{"api-max-age"}},
		{"json without validator", evidence(hop("https://www.example.com/api/cart", 200, jsonType, "Cache-Control: max-age=30")), []string{"api-validator"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, f := range r.EvaluateResponse(tt.ev, KindPage) {
				if !slices.Contains(got, f.Rule) {
					got = append(got, f.Rule)
				}
			}
			slices.Sort(got)
			assert.Equal(t, tt.want, got)
		})
	}
}

func policyTargets(t *testing.T, html string) []SubresourceTarget {
	t.Helper()
	r, err := LoadFile("../../../docs/cache-policy.checks.yaml")
	require.NoError(t, err)
	pageURL, _ := url.Parse("https://www.example.com/p")
	return r.SelectSubresources([]PageRefs{{Page: pageURL.String(), Refs: r.CollectSubresources(page(t, html), pageURL)}})
}

func checkTarget(t *testing.T, targets []SubresourceTarget, rule, asset string, headers ...string) []string {
	t.Helper()
	for _, target := range targets {
		if target.Rule == rule && target.URL == "https://www.example.com"+asset {
			var got []string
			for _, f := range target.CheckSubresource(evidence(hop(target.URL, 200, headers...)), nil) {
				got = append(got, f.Rule+": "+f.Source)
			}
			return got
		}
	}
	t.Fatalf("no target of %s for %s in %v", rule, asset, targets)
	return nil
}

func TestCachePolicyExampleChecksReferencedAssets(t *testing.T) {
	targets := policyTargets(t, `<link rel="stylesheet" href="/static/app.1a2b3c4d5e.css"><link rel="stylesheet" href="/static/legacy.css"><script src="/a.js"></script>`)
	year := "Cache-Control: public, max-age=31536000"
	assert.Empty(t, checkTarget(t, targets, "hashed-links", "/static/app.1a2b3c4d5e.css", year))
	assert.Equal(t, []string{"hashed-links: https://www.example.com/p"}, checkTarget(t, targets, "hashed-links", "/static/app.1a2b3c4d5e.css", "Cache-Control: public, max-age=3600"))
	assert.Empty(t, checkTarget(t, targets, "long-ttl-links", "/static/legacy.css", "Cache-Control: public, max-age=3600"))
	assert.Equal(t, []string{"long-ttl-links: https://www.example.com/p"}, checkTarget(t, targets, "long-ttl-links", "/static/legacy.css", year))
}

func TestCachePolicyExampleReachesTheCommonReferences(t *testing.T) {
	targets := policyTargets(t, `<link rel="stylesheet preload" href="/a.1a2b3c4d5e.css"><link rel="icon" href="/i.1a2b3c4d5e.ico"><link rel="preload" as="font" href="/f.1a2b3c4d5e.woff2"><link rel="modulepreload" href="/m.1a2b3c4d5e.js">
		<picture><source srcset="/p.1a2b3c4d5e.avif 1x"><img src="/p.1a2b3c4d5e.jpg"></picture>`)
	bad := "Cache-Control: public, max-age=60"
	for _, a := range []string{"/a.1a2b3c4d5e.css", "/i.1a2b3c4d5e.ico", "/f.1a2b3c4d5e.woff2", "/m.1a2b3c4d5e.js"} {
		assert.Len(t, checkTarget(t, targets, "hashed-links", a, bad), 1, a)
	}
	for _, a := range []string{"/p.1a2b3c4d5e.avif", "/p.1a2b3c4d5e.jpg"} {
		assert.Len(t, checkTarget(t, targets, "hashed-assets", a, bad), 1, a)
	}
}

func TestCachePolicyExampleVaryAndFormats(t *testing.T) {
	targets := policyTargets(t, `<img src="/i/a.jpg">`)
	vary := func(lines ...string) []string {
		return checkTarget(t, targets, "negotiated-avif-vary", "/i/a.jpg", append([]string{"Content-Type: image/avif"}, lines...)...)
	}
	assert.Len(t, vary("Vary: Accept-Encoding"), 1, "Accept-Encoding is not Accept")
	assert.Len(t, vary(), 1)
	assert.Empty(t, vary("Vary: Accept"))
	assert.Empty(t, vary("vary: accept"))
	assert.Empty(t, vary("Vary: Accept-Encoding", "Vary: Accept"))
	assert.Empty(t, vary("Vary: *"))

	format := func(rule, contentType string) []string {
		return checkTarget(t, targets, rule, "/i/a.jpg", "Content-Type: "+contentType)
	}
	assert.Len(t, format("no-avif-for-jpeg-clients", "image/avif"), 1)
	assert.Empty(t, format("no-avif-for-jpeg-clients", "image/svg+xml"))
	assert.Len(t, format("no-webp-for-jpeg-clients", "image/webp"), 1)
	assert.Empty(t, format("no-webp-for-jpeg-clients", "image/gif"))
}

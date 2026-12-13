package sitecheck

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const imageRules = `
decisions:
  image-negotiation: false
rules:
  - id: image-format-avif
    tags: [req-10, Req-65.1]
    type: subresource
    select: ["img[src]", "img[srcset]", "source[srcset]"]
    sample: 2
    request:
      headers:
        Accept: "image/avif,*/*;q=0.8"
    check: header
    name: Content-Type
    value: {regex: '^image/avif(;|$)'}
  - id: image-vary-accept
    tags: [req-10, Req-65.1]
    type: subresource
    select: ["img[src]"]
    check: header
    name: Vary
    value: {regex: '(?i)(^|,\s*)(accept|\*)\s*(,|$)'}
    enabled-if: image-negotiation
  - id: image-status
    tags: [Req-64.7]
    type: subresource
    select: ["img[src]"]
    check: status
    expect: ["200"]
`

func TestLintSubresource(t *testing.T) {
	for name, tc := range map[string]struct {
		rule string
		want string
	}{
		"no select":           {"{id: a, type: subresource, check: status, expect: ['200']}", "select is required"},
		"bad selector":        {"{id: a, type: subresource, select: ['img['], check: status, expect: ['200']}", "invalid selector"},
		"no check":            {"{id: a, type: subresource, select: [img]}", "check is required"},
		"unknown check":       {"{id: a, type: subresource, select: [img], check: proto, expect: [x]}", `unknown check "proto"`},
		"negative":            {"{id: a, type: subresource, select: [img], sample: -1, check: status, expect: ['200']}", "sample must not be negative"},
		"check fields":        {"{id: a, type: subresource, select: [img], check: header}", "header rule needs one of"},
		"status needs expect": {"{id: a, type: subresource, select: [img], check: status}", "expect is required"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte("rules:\n  - " + tc.rule + "\n"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
	_, err := Load([]byte(imageRules))
	assert.NoError(t, err)
}

func page(t *testing.T, html string) *goquery.Document {
	t.Helper()
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	require.NoError(t, err)
	return doc
}

func TestCollectSubresources(t *testing.T) {
	r := mustLoad(t, imageRules)
	doc := page(t, `<html><body>
		<img src="/image/b">
		<img src="/image/a" srcset="/image/w_100,h_100/a 1x, https://cdn.example/a.avif 2x,">
		<picture><source srcset="/image/c 480w, /image/d 800w"></picture>
		<img src="data:image/gif;base64,R0lGOD">
		<img src="#frag"><img src="/image/a#top"><img src="">
		<script src="/app.js"></script>
	</body></html>`)
	pageURL, _ := url.Parse("https://shop.example/p/1?x=1")
	refs := r.CollectSubresources(doc, pageURL)

	byRule := map[string][]string{}
	for _, ref := range refs {
		byRule[ref.Rule] = append(byRule[ref.Rule], ref.URL)
	}
	assert.Equal(t, []string{
		"https://cdn.example/a.avif",
		"https://shop.example/image/a",
		"https://shop.example/image/b",
		"https://shop.example/image/c",
		"https://shop.example/image/d",
		"https://shop.example/image/w_100,h_100/a",
	}, byRule["image-format-avif"])
	assert.Equal(t, []string{
		"https://cdn.example/a.avif",
		"https://shop.example/image/a",
		"https://shop.example/image/b",
		"https://shop.example/image/w_100,h_100/a",
	}, byRule["image-status"], "an img[src] also contributes its srcset candidates")
	assert.NotContains(t, byRule, "image-vary-accept", "a rule that a decision switches off selects nothing")
}

func TestCollectSubresourcesOnAPageWithoutImages(t *testing.T) {
	r := mustLoad(t, imageRules)
	pageURL, _ := url.Parse("https://shop.example/")
	assert.Empty(t, r.CollectSubresources(page(t, `<html><body><p>hi</p></body></html>`), pageURL))
}

func TestSrcsetURLs(t *testing.T) {
	for in, want := range map[string][]string{
		"a.jpg":                            {"a.jpg"},
		"a.jpg 1x, b.jpg 2x":               {"a.jpg", "b.jpg"},
		"a.jpg,b.jpg":                      {"a.jpg,b.jpg"},
		"a.jpg, b.jpg":                     {"a.jpg", "b.jpg"},
		"/i/w_100,h_100/a 480w,/i/b 800w":  {"/i/w_100,h_100/a", "/i/b"},
		"  \n a.jpg\n 1x ,\n b.jpg 2x ,  ": {"a.jpg", "b.jpg"},
		"":                                 nil,
	} {
		assert.Equal(t, want, srcsetURLs(in), in)
	}
}

func TestSelectSubresources(t *testing.T) {
	r := mustLoad(t, strings.Replace(imageRules, "image-negotiation: false", "image-negotiation: true", 1))
	ref := func(rule, u string) vo.SubresourceRef { return vo.SubresourceRef{Rule: rule, URL: u} }
	targets := r.SelectSubresources([]PageRefs{
		{Page: "https://x/p/2", Refs: []vo.SubresourceRef{ref("image-format-avif", "https://x/i/c"), ref("image-format-avif", "https://x/i/a"), ref("image-status", "https://x/i/a")}},
		{Page: "https://x/p/1", Refs: []vo.SubresourceRef{ref("image-format-avif", "https://x/i/a"), ref("image-format-avif", "https://x/i/b"), ref("image-status", "https://x/i/b")}},
	})
	got := make([]string, 0, len(targets))
	for _, tg := range targets {
		got = append(got, tg.Rule+" "+tg.URL+" from "+tg.Source)
	}
	assert.Equal(t, []string{
		"image-format-avif https://x/i/a from https://x/p/1",
		"image-format-avif https://x/i/b from https://x/p/1",
		"image-status https://x/i/a from https://x/p/2",
		"image-status https://x/i/b from https://x/p/1",
	}, got, "sample: 2 keeps the first two sorted urls, the source is the first page in sorted order")
	assert.Equal(t, "image/avif,*/*;q=0.8", targets[0].Headers.Get("Accept"))
	assert.Nil(t, targets[2].Headers)
	assert.NotEqual(t, targets[0].FetchKey(), targets[2].FetchKey())
	assert.Equal(t, targets[0].FetchKey(), SubresourceTarget{URL: "https://x/i/a", Headers: http.Header{"Accept": {"image/avif,*/*;q=0.8"}}}.FetchKey())
}

func TestCheckSubresourceLocatesTheFinding(t *testing.T) {
	r := mustLoad(t, imageRules)
	targets := r.SelectSubresources([]PageRefs{{Page: "https://x/p/1", Refs: []vo.SubresourceRef{
		{Rule: "image-format-avif", URL: "https://x/i/a"}, {Rule: "image-status", URL: "https://x/i/a"},
	}}})
	require.Len(t, targets, 2)

	// the response came after a redirect, the finding is still about the url of the page's image
	redirected := evidence(hop("https://x/i/a", 301), hop("https://cdn/i/a", 200, "Content-Type: image/jpeg"))
	findings := targets[0].CheckSubresource(redirected, nil)
	require.Len(t, findings, 1)
	assert.Equal(t, "image-format-avif", findings[0].Rule)
	assert.Equal(t, "https://x/i/a", findings[0].URL)
	assert.Equal(t, "https://x/p/1", findings[0].Source)
	assert.Equal(t, []string{"req-10", "Req-65.1"}, findings[0].Tags)
	assert.Contains(t, findings[0].Message, "image/jpeg")

	assert.Empty(t, targets[0].CheckSubresource(evidence(hop("https://x/i/a", 200, "Content-Type: image/avif")), nil))
	notFound := targets[1].CheckSubresource(evidence(hop("https://x/i/a", 404)), nil)
	require.Len(t, notFound, 1)
	assert.Contains(t, notFound[0].Message, "status 404, want 200")

	failed := targets[1].Failed(assert.AnError)
	assert.Equal(t, "https://x/i/a", failed.URL)
	assert.Equal(t, "https://x/p/1", failed.Source)
	assert.Contains(t, failed.Message, "request failed")
}

func TestSubresourceRulesDoNotRunOnPagesAndNameTheirHeaders(t *testing.T) {
	r := mustLoad(t, imageRules)
	out := r.CheckResponse(evidence(hop("https://x/p/1", 200)), KindPage)
	assert.Empty(t, out.Ran)
	assert.Empty(t, out.Findings)
	assert.Equal(t, []string{"Content-Type"}, r.HeaderNames())

	on := mustLoad(t, strings.Replace(imageRules, "image-negotiation: false", "image-negotiation: true", 1))
	assert.Equal(t, []string{"Content-Type", "Vary"}, on.HeaderNames())
}

func TestCollectSubresourcesAttr(t *testing.T) {
	doc := page(t, `<html><head>
		<link rel="stylesheet" href="/a.css">
		<link rel="icon" href="data:image/png;base64,xx">
		<link rel="stylesheet" href="">
		<script src="/b.js"></script>
	</head></html>`)
	pageURL, _ := url.Parse("https://x/p")
	collect := func(rule string) []string {
		var out []string
		for _, ref := range mustLoad(t, "rules:\n  - "+rule+"\n").CollectSubresources(doc, pageURL) {
			out = append(out, ref.URL)
		}
		return out
	}
	assert.Equal(t, []string{"https://x/a.css"}, collect("{id: a, type: subresource, select: ['link[rel=stylesheet]'], attr: href, check: status, expect: ['200']}"))
	assert.Equal(t, []string{"https://x/b.js"}, collect("{id: a, type: subresource, select: [script], attr: src, check: status, expect: ['200']}"))
	assert.Empty(t, collect("{id: a, type: subresource, select: ['link[rel=stylesheet]'], check: status, expect: ['200']}"), "without attr only src and srcset are read")
}

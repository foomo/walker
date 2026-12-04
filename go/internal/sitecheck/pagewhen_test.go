package sitecheck

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWhenURLLimitsPageRules(t *testing.T) {
	r := mustLoad(t, "rules:\n  - {id: c, type: count, select: [h1], count: 1, when: {url: '/de/'}}\n")
	doc := parseDoc(t, "<html><body></body></html>")

	out := r.CheckDocument(doc, mustURL(t, "https://www.example.com/fr/"))
	assert.Empty(t, out.Findings)
	assert.Empty(t, out.Ran)

	out = r.CheckDocument(doc, mustURL(t, "https://www.example.com/de/"))
	assert.Len(t, out.Findings, 1)
	assert.Equal(t, []string{"c"}, out.Ran)
}

func TestWhenHasAndNotHas(t *testing.T) {
	r := mustLoad(t, `rules:
  - id: c
    type: count
    select: [h2]
    count: 1
    when:
      has: [h1]
      not-has: ['meta[name=robots][content*=noindex]']
`)
	page := mustURL(t, "https://www.example.com/de/")
	ran := func(html string) bool {
		return len(r.CheckDocument(parseDoc(t, html), page).Ran) == 1
	}
	assert.True(t, ran("<html><body><h1>x</h1></body></html>"))
	assert.False(t, ran("<html><body><p>x</p></body></html>"))
	assert.False(t, ran(`<html><head><meta name="robots" content="noindex,follow"></head><body><h1>x</h1></body></html>`))
}

func TestWhenAppliesToCollectors(t *testing.T) {
	r := mustLoad(t, `rules:
  - id: x
    type: cross-page
    group-by: '^/(de)/'
    select: [img]
    attr: src
    when: {has: ['body.product']}
  - id: s
    type: subresource
    check: status
    expect: ['200']
    select: [img]
    when: {has: ['body.product']}
`)
	page := mustURL(t, "https://www.example.com/de/p")
	plain := parseDoc(t, `<html><body><img src="/a.png"></body></html>`)
	product := parseDoc(t, `<html><body class="product"><img src="/a.png"></body></html>`)

	assert.Empty(t, r.CollectCrossPage(plain, page))
	assert.Len(t, r.CollectCrossPage(product, page), 1)
	assert.Empty(t, r.CollectSubresources(plain, page))
	assert.Len(t, r.CollectSubresources(product, page), 1)
}

func TestWhenURLOfSubresourceRuleIsTheFetchedURL(t *testing.T) {
	r := mustLoad(t, `rules:
  - id: s
    type: subresource
    check: status
    expect: ['200']
    select: [img]
    when: {url: 'cdn\.example\.com'}
`)
	doc := parseDoc(t, `<html><body><img src="/a.png"></body></html>`)
	assert.Len(t, r.CollectSubresources(doc, mustURL(t, "https://www.example.com/de/p")), 1)
}

func TestLintWhenHas(t *testing.T) {
	_, err := Load([]byte("rules:\n  - {id: c, type: count, select: [h1], count: 1, when: {has: ['h1[']}}\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid selector")

	_, err = Load([]byte("rules:\n  - {id: h, type: header, name: X, count: 1, when: {has: [h1]}}\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "has and not-has are for rules that read a page")
}

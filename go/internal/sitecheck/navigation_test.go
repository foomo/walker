package sitecheck

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNavigationExample(t *testing.T) {
	r, err := LoadFile("../../../docs/navigation.checks.yaml")
	require.NoError(t, err)

	ids := make([]string, 0, len(r.Active()))
	for _, rule := range r.Active() {
		ids = append(ids, rule.ID)
	}
	assert.Equal(t, []string{"navigation-link-status", "navigation-link-redirect", "navigation-link-canonical", "navigation-link-robots", "page-canonical-self", "navigation-language"}, ids)

	pageURL, err := url.Parse("https://www.example.com/de/damen")
	require.NoError(t, err)
	doc := parseDoc(t, `<html><head><link rel="canonical" href="/de/herren"></head><body><nav><a href="/de/herren">m</a><a href="/fr/femmes">f</a></nav></body></html>`)

	targets := r.SelectSubresources([]PageRefs{{Page: pageURL.String(), Refs: r.CollectSubresources(doc, pageURL)}})
	perRule := map[string]int{}
	for _, tg := range targets {
		perRule[tg.Rule]++
	}
	for _, id := range ids[:4] {
		assert.Equal(t, 2, perRule[id], id)
	}

	got := map[string]string{}
	for _, f := range r.CheckDocument(doc, pageURL).Findings {
		got[f.Rule] = f.Message
	}
	assert.Contains(t, got["page-canonical-self"], "is not the page's own url")
	assert.Contains(t, got["navigation-language"], "/fr/femmes")
	assert.Len(t, got, 2)
}

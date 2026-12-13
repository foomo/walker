package sitecheck

import (
	"context"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCanonicalURLsExample(t *testing.T) {
	r, err := LoadFile("../../../docs/canonical-urls.checks.yaml")
	require.NoError(t, err)

	ids := make([]string, 0, len(r.Active()))
	for _, rule := range r.Active() {
		ids = append(ids, rule.ID)
	}
	assert.Equal(t, []string{
		"canonical-is-clean-url", "canonical-target-indexable", "canonical-header-agrees-with-html",
		"error-pages-have-no-foreign-canonical", "blocked-pages-have-no-foreign-canonical",
		"noindex-pages-have-no-foreign-canonical", "internal-links-have-no-foreign-params", "param-pages-match-clean-page",
	}, ids)

	page := mustURL(t, "https://www.example.com/de/damen?utm_source=x&page=2")
	doc := parseDoc(t, `<html><head><link rel="canonical" href="/de/damen?page=2"></head><body><main>x</main><a href="/de/herren?bvstate=1">m</a></body></html>`)
	open, err := ParseRobots(404, nil)
	require.NoError(t, err)
	out := r.CheckPage(t.Context(), doc, page, PageContext{Robots: func(context.Context, *url.URL) (*Robots, error) { return open, nil }})

	byRule := map[string]int{}
	for _, f := range out.Findings {
		byRule[f.Rule]++
	}
	assert.Equal(t, map[string]int{"internal-links-have-no-foreign-params": 1}, byRule)
	assert.Contains(t, out.Ran, "canonical-is-clean-url")
}

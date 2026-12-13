package sitecheck

import (
	"testing"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCrawlStructureExample(t *testing.T) {
	r, err := LoadFile("../../../docs/crawl-structure.checks.yaml")
	require.NoError(t, err)

	ids := make([]string, 0, len(r.Active()))
	for _, rule := range r.Active() {
		ids = append(ids, rule.ID)
	}
	assert.Equal(t, []string{"category-click-depth", "nav-links-are-categories", "categories-are-linked"}, ids)

	inList := evaluateDocument(t, r, "https://www.example.com/de", `<nav><a href="/de/damen">d</a><a href="/fr/femmes">f</a></nav>`)
	assert.Empty(t, inList)
	outside := evaluateDocument(t, r, "https://www.example.com/de", `<nav><a href="/de/damen">d</a><a href="/de/outlet">o</a></nav>`)
	require.Len(t, outside, 1)
	assert.Equal(t, "nav-links-are-categories", outside[0].Rule)

	set := func(rule string, urls ...string) []vo.LinkSet { return []vo.LinkSet{{Rule: rule, URLs: urls}} }
	deep := r.CheckClickDepth([]PageLinks{
		{Page: "https://www.example.com/de", Sets: set("category-click-depth", "https://www.example.com/de/a")},
		{Page: "https://www.example.com/de/a", Sets: set("category-click-depth", "https://www.example.com/de/a/b")},
		{Page: "https://www.example.com/de/a/b", Sets: set("category-click-depth", "https://www.example.com/de/a/b/c")},
		{Page: "https://www.example.com/de/a/b/c", Sets: set("category-click-depth", "https://www.example.com/de/a/b/c/d")},
		{Page: "https://www.example.com/de/a/b/c/d"},
	}, []string{"https://www.example.com/de"})
	require.Len(t, deep["https://www.example.com/de/a/b/c/d"].Findings, 1)
	assert.Equal(t, "category-click-depth", deep["https://www.example.com/de/a/b/c/d"].Findings[0].Rule)

	listed := r.CheckLinkedFrom([]PageLinks{
		{Page: "https://www.example.com/de", Sets: set("categories-are-linked", "https://www.example.com/de/damen", "https://www.example.com/de/herren", "https://www.example.com/fr/femmes")},
	})
	require.Len(t, listed["https://www.example.com/de"].Findings, 1)
	assert.Contains(t, listed["https://www.example.com/de"].Findings[0].Message, "/fr/hommes")
}

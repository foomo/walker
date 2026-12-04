package sitecheck

import (
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const uniqueRule = `
rules:
  - id: u
    type: unique
    group-by: '^/(de|fr)/'
    sources: [{select: title, text: true}]
`

func titlePage(title string) string {
	return fmt.Sprintf("<html><head><title>%s</title></head><body></body></html>", title)
}

func checkUnique(t *testing.T, rules string, pages map[string]string) map[string]Outcome {
	t.Helper()
	r := mustLoad(t, rules)
	urls := make([]string, 0, len(pages))
	for u := range pages {
		urls = append(urls, u)
	}
	sort.Strings(urls)
	var collected []PageValues
	for _, u := range urls {
		if values := r.CollectCrossPage(parseDoc(t, pages[u]), mustURL(t, u)); len(values) > 0 {
			collected = append(collected, PageValues{Page: u, Values: values})
		}
	}
	return r.CheckCrossPage(collected)
}

func TestUniqueFlagsDuplicates(t *testing.T) {
	got := checkUnique(t, uniqueRule, map[string]string{
		"https://x/de/a": titlePage("Same"),
		"https://x/de/b": titlePage("Same"),
		"https://x/de/c": titlePage("Other"),
		"https://x/fr/a": titlePage("Same"),
	})
	require.Len(t, got["https://x/de/a"].Findings, 1)
	assert.Contains(t, got["https://x/de/a"].Findings[0].Message, "https://x/de/b")
	assert.Contains(t, got["https://x/de/a"].Findings[0].Message, `"Same"`)
	require.Len(t, got["https://x/de/b"].Findings, 1)
	assert.Contains(t, got["https://x/de/b"].Findings[0].Message, "https://x/de/a")
	for _, page := range []string{"https://x/de/c", "https://x/fr/a"} {
		assert.Empty(t, got[page].Findings, page)
		assert.Equal(t, []string{"u"}, got[page].Ran, page)
	}
}

func TestUniqueRespectsWhen(t *testing.T) {
	rules := uniqueRule + "    when: {not-has: ['meta[name=robots][content*=noindex]']}\n"
	got := checkUnique(t, rules, map[string]string{
		"https://x/de/a": titlePage("Same"),
		"https://x/de/b": `<html><head><title>Same</title><meta name="robots" content="noindex"></head></html>`,
	})
	assert.Empty(t, got["https://x/de/a"].Findings)
	assert.Empty(t, got["https://x/de/b"].Ran, "a page the condition leaves out did not run the rule")
}

func TestUniqueNormalize(t *testing.T) {
	got := checkUnique(t, uniqueRule, map[string]string{
		"https://x/de/a": titlePage("A  b"),
		"https://x/de/b": titlePage("A b"),
		"https://x/de/c": titlePage("Same"),
		"https://x/de/d": titlePage("same"),
	})
	assert.NotEmpty(t, got["https://x/de/a"].Findings)
	assert.NotEmpty(t, got["https://x/de/b"].Findings)
	assert.Empty(t, got["https://x/de/c"].Findings)

	lower := checkUnique(t, uniqueRule+"    normalize: [lower]\n", map[string]string{
		"https://x/de/c": titlePage("Same"),
		"https://x/de/d": titlePage("same"),
	})
	assert.NotEmpty(t, lower["https://x/de/c"].Findings)
}

func TestUniqueNamesAtMostFivePages(t *testing.T) {
	pages := map[string]string{}
	for i := 0; i < 9; i++ {
		pages[fmt.Sprintf("https://x/de/%d", i)] = titlePage("Same")
	}
	got := checkUnique(t, uniqueRule, pages)
	require.Len(t, got["https://x/de/0"].Findings, 1)
	assert.Contains(t, got["https://x/de/0"].Findings[0].Message, "and 3 more")
}

func TestLintUnique(t *testing.T) {
	for name, tc := range map[string]struct{ rule, want string }{
		"no group-by": {"{id: u, type: unique, sources: [{select: title, text: true}]}", "group-by is required"},
		"no capture":  {"{id: u, type: unique, group-by: '^/de/', sources: [{select: title, text: true}]}", "capture group"},
		"no source":   {"{id: u, type: unique, group-by: '(x)'}", "unique takes exactly one source"},
		"two sources": {"{id: u, type: unique, group-by: '(x)', sources: [{select: a, text: true}, {select: b, text: true}]}", "unique takes exactly one source"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte("rules:\n  - " + tc.rule + "\n"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestUniqueIgnoresPagesWithoutAValue(t *testing.T) {
	got := checkUnique(t, uniqueRule, map[string]string{
		"https://x/de/a": titlePage("Same"),
		"https://x/de/b": "<html><head></head></html>",
		"https://x/de/c": titlePage(" "),
	})
	assert.Empty(t, got["https://x/de/b"].Ran)
	assert.Empty(t, got["https://x/de/c"].Ran)
	assert.Equal(t, []string{"u"}, got["https://x/de/a"].Ran)
}

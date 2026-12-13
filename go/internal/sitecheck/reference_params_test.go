package sitecheck

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const paramRules = `
ownhosts: [www.example.com]
rules:
  - id: internal-links-have-no-foreign-params
    tags: [reference-params]
    type: reference
    sources:
      - {select: 'a[href]', attr: href}
    own: true
    allow-params: [page]
`

func TestReferenceAllowParams(t *testing.T) {
	r := mustLoad(t, paramRules)
	pageURL := mustURL(t, "https://www.example.com/de/")
	check := func(rules *Rules, href string) []string {
		out := rules.CheckDocument(parseDoc(t, `<a href="`+href+`">x</a>`), pageURL)
		messages := make([]string, 0, len(out.Findings))
		for _, f := range out.Findings {
			messages = append(messages, f.Message)
		}
		return messages
	}

	assert.Empty(t, check(r, "/damen"))
	assert.Empty(t, check(r, "/damen?page=2"))
	assert.Empty(t, check(r, "https://other.example/x?y=1"))
	assert.Empty(t, check(r, "mailto:a@example.com?subject=x"))

	m := check(r, "/damen?utm_source=x")
	require.Len(t, m, 1)
	assert.Contains(t, m[0], "utm_source")

	m = check(r, "/damen?page=2&bvstate=1")
	require.Len(t, m, 1)
	assert.Contains(t, m[0], "bvstate")
	assert.NotContains(t, m[0], "parameter page")

	m = check(r, "/damen?a=1&b=2&a=3")
	assert.Len(t, m, 2, "one finding per key, a repeated key counts once")

	t.Run("without own every host is judged", func(t *testing.T) {
		rules := mustLoad(t, `rules:
  - id: p
    type: reference
    sources: [{select: 'a[href]', attr: href}]
    allow-params: [page]
`)
		assert.Len(t, check(rules, "https://other.example/x?y=1"), 1)
	})

	t.Run("an empty list forbids any query", func(t *testing.T) {
		rules := mustLoad(t, `rules:
  - id: p
    type: reference
    sources: [{select: 'a[href]', attr: href}]
    allow-params: []
`)
		assert.Empty(t, check(rules, "/damen"))
		assert.Len(t, check(rules, "/damen?page=2"), 1)
	})

	t.Run("it combines with forbid-url", func(t *testing.T) {
		rules := mustLoad(t, `rules:
  - id: p
    type: reference
    sources: [{select: 'a[href]', attr: href}]
    forbid-url: '/herren'
    allow-params: [page]
`)
		assert.Len(t, check(rules, "/herren?page=2&x=1"), 2)
	})

	t.Run("lint", func(t *testing.T) {
		for rule, want := range map[string]string{
			"{id: a, type: reference, own: true, sources: [{select: a, attr: href}], allow-params: []}": "own needs ownhosts",
			"{id: a, type: status, expect: ['200'], own: true}":                                         "own is only for reference",
		} {
			_, err := Load([]byte("rules:\n  - " + rule + "\n"))
			require.Error(t, err, rule)
			assert.Contains(t, err.Error(), want)
		}
	})
}

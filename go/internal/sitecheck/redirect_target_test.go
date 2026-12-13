package sitecheck

import (
	"strings"
	"testing"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const canonicalRule = `
rules:
  - id: canonical
    tags: [canonical]
    type: redirect
    from: any
    max-hops: 1
    code: 301
    target:
      scheme: https
      host: www.example.com
      lowercase-path: true
      strip-trailing-slash: true
`

func TestRedirectTarget(t *testing.T) {
	r := mustLoad(t, canonicalRule)
	tests := []struct {
		name string
		ev   []vo.Hop
		want string
	}{
		{"apex to canonical", chain(hop("https://example.com/de/damen?a=B", 301), hop("https://www.example.com/de/damen?a=B", 200)), ""},
		{"all violations in one hop", chain(hop("http://example.com/DE/Damen/Schuhe/", 301), hop("https://www.example.com/de/damen/schuhe", 200)), ""},
		{"root keeps its slash", chain(hop("http://example.com/", 301), hop("https://www.example.com/", 200)), ""},
		{"already canonical", chain(hop("https://www.example.com/de/damen", 200)), ""},
		{"canonical redirects", chain(hop("https://www.example.com/de/damen", 301), hop("https://www.example.com/de/damen", 200)), "already canonical, redirects"},
		{"302", chain(hop("https://example.com/de", 302), hop("https://www.example.com/de", 200)), "first redirect is 302, want 301"},
		{"query changed", chain(hop("https://example.com/de?a=1&b=2", 301), hop("https://www.example.com/de?b=2&a=1", 200)), "want https://www.example.com/de?a=1&b=2"},
		{"case kept", chain(hop("https://example.com/DE", 301), hop("https://www.example.com/DE", 200)), "want https://www.example.com/de"},
		{"slash kept", chain(hop("https://example.com/de/", 301), hop("https://www.example.com/de/", 200)), "want https://www.example.com/de"},
		{"two hops", chain(hop("http://example.com/de", 301), hop("https://example.com/de", 301), hop("https://www.example.com/de", 200)), "2 redirects, max 1"},
		{"no redirect", chain(hop("http://example.com/de", 200)), "want https://www.example.com/de"},
		{"escapes keep their case", chain(hop("https://example.com/de/Sch%C3%B6n", 301), hop("https://www.example.com/de/sch%C3%B6n", 200)), ""},
		{"loop", chain(hop("https://example.com/de", 301), hop("https://example.com/de", 301), hop("https://example.com/de", 301)), "redirect loop"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings := r.EvaluateResponse(evidence(tt.ev...), "page")
			if tt.want == "" {
				assert.Empty(t, findings)
				return
			}
			require.NotEmpty(t, findings)
			var messages string
			var messagesSb56 strings.Builder
			for _, f := range findings {
				messagesSb56.WriteString(f.Message + "\n")
			}
			messages += messagesSb56.String()
			assert.Contains(t, messages, tt.want)
		})
	}
}

func TestRedirectTarget_WhenHostLimitsTheRule(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: apex
    type: redirect
    from: any
    when: {host: example.com}
    target: {scheme: https, host: www.example.com}
`)
	assert.Empty(t, r.CheckResponse(evidence(hop("https://other.ch/", 200)), "page").Ran)
	assert.Equal(t, []string{"apex"}, r.CheckResponse(evidence(hop("https://example.com/", 301), hop("https://www.example.com/", 200)), "page").Ran)
}

func TestRedirectTarget_PathMapping(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: legacy
    tags: [canonical]
    type: redirect
    from: any
    max-hops: 2
    target:
      scheme: https
      host: www.example.com
      path-mapping: true
`)
	tests := []struct {
		name string
		ev   []vo.Hop
		want string
	}{
		{"host first", chain(hop("http://example.com/old", 301), hop("https://www.example.com/old", 301), hop("https://www.example.com/new", 200)), ""},
		{"path first", chain(hop("http://example.com/old", 301), hop("http://example.com/new", 301), hop("https://www.example.com/new", 200)), "host and scheme come first"},
		{"already on the host", chain(hop("https://www.example.com/old", 301), hop("https://www.example.com/new", 200)), ""},
		{"three hops", chain(hop("http://example.com/old", 301), hop("https://example.com/old", 301), hop("https://www.example.com/old", 301), hop("https://www.example.com/new", 200)), "3 redirects, max 2"},
		{"not redirected", chain(hop("http://example.com/old", 200)), "not redirected"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings := r.EvaluateResponse(evidence(tt.ev...), "page")
			if tt.want == "" {
				assert.Empty(t, findings)
				return
			}
			require.NotEmpty(t, findings)
			assert.Contains(t, findings[0].Message, tt.want)
		})
	}
}

func TestRedirectTarget_Lint(t *testing.T) {
	_, err := Load([]byte("rules:\n  - id: a\n    type: redirect\n    from: http\n"))
	require.Error(t, err, "to is required without a target")

	_, err = Load([]byte("rules:\n  - id: a\n    type: redirect\n    from: ftp\n    to: https\n"))
	require.Error(t, err)

	_, err = Load([]byte("rules:\n  - id: a\n    type: redirect\n    from: any\n    target: {}\n"))
	require.Error(t, err, "an empty target says nothing")

	_, err = Load([]byte("rules:\n  - id: a\n    type: redirect\n    from: any\n    target: {scheme: ftp}\n"))
	require.Error(t, err)

	_, err = Load([]byte("rules:\n  - id: a\n    type: redirect\n    from: any\n    max-hops: -1\n    target: {scheme: https}\n"))
	require.Error(t, err)

	_, err = Load([]byte("rules:\n  - id: a\n    type: redirect\n    from: any\n    hops: 1\n    max-hops: 2\n    target: {scheme: https}\n"))
	require.Error(t, err, "hops and max-hops exclude each other")

	_, err = Load([]byte("rules:\n  - id: a\n    type: header\n    name: X\n    count: 1\n    target: {scheme: https}\n"))
	require.Error(t, err, "target is only for redirect rules")
}

func chain(hops ...vo.Hop) []vo.Hop { return hops }

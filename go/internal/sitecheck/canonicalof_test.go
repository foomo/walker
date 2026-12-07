package sitecheck

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func canonicalOfRules(extra string) string {
	return `rules:
  - id: canonical-is-clean-url
    tags: [canonical-of]
    type: canonical-of
` + extra
}

func TestCanonicalOf(t *testing.T) {
	const origin = "https://www.example.com"
	for name, tc := range map[string]struct {
		rule      string
		page      string
		canonical string
		want      string
	}{
		"clean page, self canonical":     {"    allow-params: [page]\n", "/damen", `<link rel="canonical" href="/damen">`, ""},
		"order is sorted":                {"    allow-params: [a, b]\n", "/damen?b=2&a=1", `<link rel="canonical" href="/damen?a=1&b=2">`, ""},
		"order differs":                  {"    allow-params: [a, b]\n", "/damen?b=2&a=1", `<link rel="canonical" href="/damen?b=2&a=1">`, "order"},
		"as-given keeps the page order":  {"    allow-params: [a, b]\n    param-order: as-given\n", "/damen?b=2&a=1", `<link rel="canonical" href="/damen?b=2&a=1">`, ""},
		"as-given flags sorted":          {"    allow-params: [a, b]\n    param-order: as-given\n", "/damen?b=2&a=1", `<link rel="canonical" href="/damen?a=1&b=2">`, "order"},
		"noise parameter is dropped":     {"    allow-params: [page]\n", "/damen?utm=x", `<link rel="canonical" href="/damen">`, ""},
		"noise parameter is kept":        {"    allow-params: [page]\n", "/damen?utm=x", `<link rel="canonical" href="/damen?utm=x">`, "keeps parameter utm"},
		"canonical is the noisy page":    {"    allow-params: [page]\n", "/damen?page=2&utm=x", `<link rel="canonical" href="/damen?page=2&utm=x">`, "keeps parameter utm"},
		"allowlisted parameter dropped":  {"    allow-params: [page]\n", "/damen?page=2", `<link rel="canonical" href="/damen">`, "drops parameter page"},
		"no allowlist means no query":    {"", "/damen?page=2", `<link rel="canonical" href="/damen?page=2">`, "keeps parameter page"},
		"relative canonical":             {"    allow-params: [page]\n", "/damen?utm=x&page=2", `<link rel="canonical" href="?page=2">`, ""},
		"absolute canonical":             {"    allow-params: [page]\n", "/damen?utm=x", `<link rel="canonical" href="https://www.example.com/damen">`, ""},
		"other host":                     {"    allow-params: [page]\n", "/damen", `<link rel="canonical" href="https://example.com/damen">`, "points to https://example.com/damen, want https://www.example.com/damen"},
		"other path":                     {"    allow-params: [page]\n", "/damen?utm=x", `<link rel="canonical" href="/herren">`, "points to https://www.example.com/herren, want https://www.example.com/damen"},
		"missing":                        {"    allow-params: [page]\n", "/damen", `<p>none</p>`, "no canonical link"},
		"empty":                          {"    allow-params: [page]\n", "/damen", `<link rel="canonical" href="">`, "no canonical link"},
		"two equal canonicals":           {"    allow-params: [page]\n", "/damen", `<link rel="canonical" href="/damen"><link rel="canonical" href="https://www.example.com/damen">`, ""},
		"two different canonicals":       {"    allow-params: [page]\n", "/damen", `<link rel="canonical" href="/damen"><link rel="canonical" href="/herren">`, "2 canonical links"},
		"fragment is ignored":            {"    allow-params: [page]\n", "/damen", `<link rel="canonical" href="/damen#top">`, ""},
		"fragment flagged when stripped": {"    allow-params: [page]\n    strip-fragment: true\n", "/damen", `<link rel="canonical" href="/damen#top">`, "fragment"},
		"repeated key keeps its order":   {"    allow-params: [a]\n", "/x?a=2&a=1", `<link rel="canonical" href="/x?a=2&a=1">`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := mustLoad(t, canonicalOfRules(tc.rule))
			pageURL := mustURL(t, origin+tc.page)
			doc := parseDoc(t, "<html><head>"+tc.canonical+"</head><body></body></html>")
			out := r.CheckDocument(doc, pageURL)
			assert.Equal(t, []string{"canonical-is-clean-url"}, out.Ran)
			if tc.want == "" {
				assert.Empty(t, out.Findings)
				return
			}
			require.NotEmpty(t, out.Findings)
			assert.Contains(t, out.Findings[0].Message, tc.want)
			assert.Equal(t, pageURL.String(), out.Findings[0].URL)
			assert.Equal(t, []string{"canonical-of"}, out.Findings[0].Tags)
		})
	}
}

func TestCanonicalOfLint(t *testing.T) {
	for name, tc := range map[string]struct{ rule, want string }{
		"param-order unknown":     {"    param-order: random\n", "param-order"},
		"allow-params elsewhere":  {"", ""},
		"sources are not allowed": {"    sources:\n      - {select: a, attr: href}\n", "sources"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte(canonicalOfRules(tc.rule)))
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
	_, err := Load([]byte("rules:\n  - {id: x, type: count, select: [h1], count: 1, allow-params: [a]}\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "allow-params")
}

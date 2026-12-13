package sitecheck

import (
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCanonicalHostExample(t *testing.T) {
	r, err := LoadFile("../../../docs/canonical-host.checks.yaml")
	require.NoError(t, err)
	ids := func(findings []vo.CheckFinding) []string {
		out := make([]string, 0, len(findings))
		for _, f := range findings {
			out = append(out, f.Rule)
		}
		return out
	}

	assert.Empty(t, r.EvaluateResponse(evidence(hop("http://example.com/DE/Damen/Schuhe/", 301), hop("https://www.example.com/de/damen/schuhe", 200)), "page"))
	assert.Empty(t, r.EvaluateResponse(evidence(hop("https://www.example.com/de/damen", 200)), "page"))
	assert.Equal(t, []string{"canonical-url"}, ids(r.EvaluateResponse(evidence(hop("http://example.com/de", 301), hop("https://example.com/de", 301), hop("https://www.example.com/de", 200)), "page")))
	assert.Equal(t, []string{"lands-on-200"}, ids(r.EvaluateResponse(evidence(hop("https://www.example.com/de/x", 404)), "page")))

	for _, probe := range []string{"https://example.com/robots.txt"} {
		assert.Empty(t, r.EvaluateResponse(evidence(hop(probe, 301), hop("https://www.example.com/robots.txt", 200)), "probe"))
		assert.Equal(t, []string{"apex-redirects-files"}, ids(r.EvaluateResponse(evidence(hop(probe, 302), hop("https://www.example.com/robots.txt", 200)), "probe")))
	}

	assert.Equal(t, []string{"apex-redirects-files"}, ids(r.EvaluateResponse(evidence(hop("https://example.com/robots.txt", 301), hop("https://www.example.com/other.txt", 200)), "probe")))
	assert.Equal(t, []string{"apex-redirects-files"}, ids(r.EvaluateResponse(evidence(hop("https://example.com/robots.txt", 200)), "probe")))

	loc, _ := url.Parse("https://www.example.com/sitemap_index.xml")
	out := r.CheckSitemap(t.Context(), []byte(`<urlset><url><loc>https://example.com/a</loc></url></urlset>`), loc, nil)
	assert.Equal(t, []string{"sitemap-no-apex"}, ids(out.Findings))
	out = r.CheckSitemap(t.Context(), []byte(`<urlset><url><loc>https://www.example.com/a</loc></url><url><loc>https://other.com/a</loc></url></urlset>`), loc, nil)
	assert.Empty(t, out.Findings)

	legacy := mustLoadFile(t, "../../../docs/canonical-host.checks.yaml", "legacy-urls: false", "legacy-urls: true")
	assert.Empty(t, legacy.EvaluateResponse(evidence(hop("http://example.com/old", 301), hop("https://www.example.com/old", 301), hop("https://www.example.com/new", 200)), "page"))
	assert.Contains(t, ids(r.EvaluateResponse(evidence(hop("http://example.com/old", 301), hop("https://www.example.com/old", 301), hop("https://www.example.com/new", 200)), "page")), "canonical-url")
}

func mustLoadFile(t *testing.T, path, old, replacement string) *Rules {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	r, err := Load([]byte(strings.Replace(string(data), old, replacement, 1)))
	require.NoError(t, err)
	return r
}

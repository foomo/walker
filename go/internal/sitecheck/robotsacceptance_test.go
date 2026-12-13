package sitecheck

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func probeAll(t *testing.T, r *Rules, body string, hops ...vo.Hop) []vo.CheckFinding {
	t.Helper()
	ev := vo.ResponseEvidence{Hops: hops}
	out := r.CheckResponse(ev, KindProbe)
	if len(hops) == 1 {
		robots := r.CheckRobotsFile([]byte(body), hops[0])
		out.Findings = append(out.Findings, robots.Findings...)
	}
	return out.Findings
}

func rulesOf(findings []vo.CheckFinding) []string {
	ids := make([]string, 0, len(findings))
	for _, f := range findings {
		ids = append(ids, f.Rule)
	}
	return ids
}

func headerHop(url string, status int, headers map[string]string) vo.Hop {
	h := http.Header{}
	for k, v := range headers {
		h.Set(k, v)
	}
	return vo.Hop{URL: url, Status: status, Headers: h}
}

func TestRobotsExample(t *testing.T) {
	r, err := LoadFile("../../../docs/robots.checks.yaml")
	require.NoError(t, err)

	const canonical = "https://www.example.com/robots.txt"
	const good = "User-agent: *\nDisallow: /cart\nSitemap: https://www.example.com/sitemap_index.xml\n"
	ok := map[string]string{"Content-Type": "text/plain; charset=utf-8", "Cache-Control": "public, max-age=3600"}

	t.Run("a good file passes", func(t *testing.T) {
		assert.Empty(t, probeAll(t, r, good, headerHop(canonical, 200, ok)))
	})
	t.Run("AC-25.1 type and content", func(t *testing.T) {
		html := map[string]string{"Content-Type": "text/html", "Cache-Control": "max-age=60"}
		assert.ElementsMatch(t, []string{"robots-content-type", "robots-content", "robots-content"}, rulesOf(probeAll(t, r, "User-agent: Googlebot\nDisallow:\n", headerHop(canonical, 200, html))))
		assert.Equal(t, []string{"robots-status"}, rulesOf(probeAll(t, r, good, headerHop(canonical, 404, ok)))[:1])
	})
	t.Run("AC-25.2 other hosts redirect to the canonical file", func(t *testing.T) {
		apex := headerHop("https://example.com/robots.txt", 301, nil)
		assert.Empty(t, probeAll(t, r, "", apex, headerHop(canonical, 200, ok)))
		own := headerHop("https://example.com/robots.txt", 200, ok)
		assert.Contains(t, rulesOf(probeAll(t, r, good, own)), "robots-one-file")
		temporary := headerHop("http://www.example.com/robots.txt", 302, nil)
		assert.Contains(t, rulesOf(probeAll(t, r, "", temporary, headerHop(canonical, 200, ok))), "robots-one-file")
	})
	t.Run("AC-25.5 cache lifetime", func(t *testing.T) {
		for _, age := range []string{"3601", "86400"} {
			long := map[string]string{"Content-Type": "text/plain", "Cache-Control": "public, max-age=" + age}
			assert.Equal(t, []string{"robots-cache"}, rulesOf(probeAll(t, r, good, headerHop(canonical, 200, long))), age)
		}
		none := map[string]string{"Content-Type": "text/plain"}
		assert.Equal(t, []string{"robots-cache"}, rulesOf(probeAll(t, r, good, headerHop(canonical, 200, none))), "no Cache-Control is not a lifetime of at most an hour")
	})
	t.Run("AC-25.9 blanket disallow and sitemap line", func(t *testing.T) {
		got := probeAll(t, r, "User-agent: *\nDisallow: /\n", headerHop(canonical, 200, ok))
		assert.Equal(t, []string{"robots-content", "robots-content"}, rulesOf(got))
		assert.ElementsMatch(t, []string{"robots.txt disallows / for *", "no Sitemap line matches ^https://www\\.example\\.com/sitemap_index\\.xml$, found none"}, messages(got))
	})
}

func TestRobotsExample_NoIndexablePageDisallowed(t *testing.T) {
	r, err := LoadFile("../../../docs/robots.checks.yaml")
	require.NoError(t, err)

	const file = "User-agent: *\nDisallow: /private\n"
	provider := func(context.Context, *url.URL) (*Robots, error) { return ParseRobots(200, []byte(file)) }
	indexable := `<html><head><title>x</title></head><body><h1>x</h1></body></html>`
	noindex := `<html><head><meta name="robots" content="noindex"></head><body><h1>x</h1></body></html>`
	check := func(path, html string) Outcome {
		u, err := url.Parse("https://www.example.com" + path)
		require.NoError(t, err)
		return r.CheckPage(t.Context(), parseDoc(t, html), u, PageContext{Robots: provider})
	}

	out := check("/private/a", indexable)
	assert.Equal(t, []string{"robots-no-indexable-disallowed"}, rulesOf(out.Findings), "an indexable page that robots.txt hides")
	assert.Equal(t, []string{"robots-no-indexable-disallowed"}, out.Ran)

	assert.Empty(t, check("/private/a", noindex).Findings, "a page that noindex keeps out of the index is meant to be hidden")
	out = check("/public/a", indexable)
	assert.Empty(t, out.Findings)
	assert.Empty(t, out.Ran, "a page robots.txt allows is not judged")
}

func TestRobotsNonProdExample(t *testing.T) {
	r, err := LoadFile("../../../docs/robots-nonprod.checks.yaml")
	require.NoError(t, err)

	const robotsURL = "https://stage.example.com/robots.txt"
	text := map[string]string{"Content-Type": "text/plain"}

	assert.Empty(t, probeAll(t, r, "User-agent: *\nDisallow: /\n", headerHop(robotsURL, 200, text)))
	got := probeAll(t, r, "User-agent: *\nDisallow:\n", headerHop(robotsURL, 200, text))
	assert.Equal(t, []string{"stage-robots-deny-all"}, rulesOf(got), "an allow-all file on a stage")

	home := "https://stage.example.com/"
	assert.Empty(t, probeAll(t, r, "", headerHop(home, 401, nil)))
	assert.Empty(t, probeAll(t, r, "", headerHop(home, 403, nil)))
	assert.Equal(t, []string{"stage-needs-credentials"}, rulesOf(probeAll(t, r, "", headerHop(home, 200, nil))), "content served without credentials")
}

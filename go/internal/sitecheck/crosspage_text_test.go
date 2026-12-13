package sitecheck

import (
	"fmt"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const fingerprintRules = `
rules:
  - id: param-pages-match-clean-page
    type: cross-page
    group-by: '^(/[^?]*)$'
    select: ['main']
    fingerprint: main
    strip: ['\d{4}-\d\d-\d\dT[\d:.]+Z?']
  - id: heading-same
    type: cross-page
    group-by: '^(/[^?]*)$'
    select: ['h1']
    text: true
    normalize: [lower]
`

func collectPages(t *testing.T, r *Rules, pages map[string]string) []PageValues {
	t.Helper()
	out := make([]PageValues, 0, len(pages))
	for rawURL, html := range pages {
		u, err := url.Parse(rawURL)
		require.NoError(t, err)
		out = append(out, PageValues{Page: rawURL, Values: r.CollectCrossPage(parseDoc(t, html), u)})
	}
	return out
}

func TestCrossPageFingerprint(t *testing.T) {
	r := mustLoad(t, fingerprintRules)
	const id = "param-pages-match-clean-page"
	page := func(price, script string) string {
		stamp := fmt.Sprintf("2026-12-07T10:11:%02d.123Z", len(script))
		return `<html><body><main>
			<h1>Schuhe</h1>
			<p>CHF   ` + price + `</p><script>` + script + `</script><style>.x{}</style>
			<span>` + stamp + `</span>
		</main></body></html>`
	}

	t.Run("equal text and different scripts pass", func(t *testing.T) {
		pages := collectPages(t, r, map[string]string{
			"https://x/damen":        page("99.00", "var a=1"),
			"https://x/damen?page=1": page("99.00", "var b=2"),
			"https://x/damen?utm=x":  page("99.00", "track(); more()"),
		})
		out := r.CheckCrossPage(pages)
		for url, o := range out {
			assert.Empty(t, o.Findings, url)
			assert.Contains(t, o.Ran, id)
		}
	})

	t.Run("a different price fails and names the pages", func(t *testing.T) {
		pages := collectPages(t, r, map[string]string{
			"https://x/damen":        page("99.00", ""),
			"https://x/damen?page=1": page("99.00", ""),
			"https://x/damen?sort=a": page("79.00", ""),
		})
		out := r.CheckCrossPage(pages)
		require.Len(t, out["https://x/damen?sort=a"].Findings, 1)
		f := out["https://x/damen?sort=a"].Findings[0]
		assert.Equal(t, id, f.Rule)
		assert.Contains(t, f.Message, "https://x/damen, https://x/damen?page=1")
		assert.Contains(t, f.Message, "main")
		assert.Empty(t, out["https://x/damen"].Findings)
		assert.Empty(t, out["https://x/damen?page=1"].Findings)
	})

	t.Run("no main is a difference", func(t *testing.T) {
		pages := collectPages(t, r, map[string]string{
			"https://x/damen":        page("99.00", ""),
			"https://x/damen?page=1": `<html><body></body></html>`,
		})
		out := r.CheckCrossPage(pages)
		ids := make([]string, 0, len(out["https://x/damen?page=1"].Findings))
		for _, f := range out["https://x/damen?page=1"].Findings {
			ids = append(ids, f.Rule)
		}
		assert.Contains(t, ids, id)
	})
}

func TestCrossPageText(t *testing.T) {
	r := mustLoad(t, fingerprintRules)
	pages := collectPages(t, r, map[string]string{
		"https://x/damen":        `<h1>Damen  <script>x()</script>Schuhe</h1>`,
		"https://x/damen?page=2": `<h1>DAMEN SCHUHE</h1>`,
		"https://x/damen?sort=a": `<h1>Herren Schuhe</h1>`,
	})
	out := r.CheckCrossPage(pages)
	assert.Empty(t, out["https://x/damen"].Findings)
	assert.Empty(t, out["https://x/damen?page=2"].Findings)
	require.Len(t, out["https://x/damen?sort=a"].Findings, 1)
	assert.Contains(t, out["https://x/damen?sort=a"].Findings[0].Message, "herren schuhe")
	assert.Contains(t, out["https://x/damen?sort=a"].Findings[0].Message, "text of h1")
}

func TestLintCrossPageText(t *testing.T) {
	for name, tc := range map[string]struct{ rule, want string }{
		"attr and text":         {"{id: a, type: cross-page, group-by: '(x)', select: h1, attr: src, text: true}", "only one of"},
		"fingerprint and attr":  {"{id: a, type: cross-page, group-by: '(x)', select: main, attr: src, fingerprint: main}", "only one of"},
		"unknown fingerprint":   {"{id: a, type: cross-page, group-by: '(x)', select: main, fingerprint: body}", "fingerprint"},
		"bad normalize":         {"{id: a, type: cross-page, group-by: '(x)', select: h1, text: true, normalize: [shout]}", "normalize"},
		"text elsewhere":        {"{id: a, type: count, select: h1, count: 1, text: true}", "text is only"},
		"fingerprint elsewhere": {"{id: a, type: count, select: h1, count: 1, fingerprint: main}", "fingerprint is only"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte("rules:\n  - " + tc.rule + "\n"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

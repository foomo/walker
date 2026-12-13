package sitecheck

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadRulesDir(t *testing.T, rules string, files map[string]string) *Rules {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
	file := filepath.Join(dir, "checks.yaml")
	require.NoError(t, os.WriteFile(file, []byte(rules), 0o600))
	r, err := LoadFile(file)
	require.NoError(t, err)
	return r
}

func TestSitemap_Absolute(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: abs\n    type: sitemap\n    absolute: true\n")
	loc, _ := url.Parse("https://www.example.com/sitemap.xml")
	body := `<urlset xmlns:xhtml="http://www.w3.org/1999/xhtml">
<url><loc>https://www.example.com/a</loc><xhtml:link rel="alternate" hreflang="fr" href="/fr/a"/></url>
<url><loc>/b</loc></url>
<url><loc>//www.example.com/c</loc></url></urlset>`
	out := r.CheckSitemap(t.Context(), []byte(body), loc, nil)
	assert.Equal(t, []string{"abs"}, out.Ran)
	assert.Equal(t, []string{
		"xhtml:link href=/fr/a is not an absolute url",
		"loc=/b is not an absolute url",
		"loc=//www.example.com/c is not an absolute url",
	}, messages(out.Findings))
}

func TestSitemap_AllowAndRequireFile(t *testing.T) {
	r := loadRulesDir(t, `
rules:
  - id: exact
    type: sitemap
    allow-file: expected.txt
    require-file: expected.txt
`, map[string]string{"expected.txt": "https://www.example.com/sitemap-de.xml\nhttps://www.example.com/sitemap-fr.xml\n"})
	loc, _ := url.Parse("https://www.example.com/sitemap_index.xml")

	out := r.CheckSitemap(t.Context(), []byte(index), loc, nil)
	assert.Empty(t, out.Findings, "the index lists exactly the expected sitemaps")

	extra := `<sitemapindex><sitemap><loc>https://www.example.com/sitemap-de.xml</loc></sitemap>
<sitemap><loc>https://www.example.com/sitemap-fr.xml</loc></sitemap>
<sitemap><loc>https://www.example.com/sitemap-it.xml</loc></sitemap></sitemapindex>`
	out = r.CheckSitemap(t.Context(), []byte(extra), loc, nil)
	assert.Equal(t, []string{"loc=https://www.example.com/sitemap-it.xml is not in expected.txt"}, messages(out.Findings))

	missing := `<sitemapindex><sitemap><loc>https://www.example.com/sitemap-de.xml</loc></sitemap></sitemapindex>`
	out = r.CheckSitemap(t.Context(), []byte(missing), loc, nil)
	assert.Equal(t, []string{"https://www.example.com/sitemap-fr.xml from expected.txt is not listed"}, messages(out.Findings))
	assert.Equal(t, "https://www.example.com/sitemap_index.xml", out.Findings[0].URL)
}

func TestSitemap_RequireFileOnlyJudgesTheStartingSitemap(t *testing.T) {
	r := loadRulesDir(t, `
rules:
  - id: all
    type: sitemap
    follow: true
    require-file: expected.txt
`, map[string]string{"expected.txt": "https://www.example.com/sitemap-de.xml\n"})
	loc, _ := url.Parse("https://www.example.com/sitemap_index.xml")
	fetch := func(context.Context, string) ([]byte, error) { return []byte(urlset), nil }
	out := r.CheckSitemap(t.Context(), []byte(index), loc, fetch)
	assert.Empty(t, out.Findings, "the sitemaps of the index are not held to the list of the index")
}

func TestSitemap_NewOptionsLint(t *testing.T) {
	for name, src := range map[string]string{
		"require-file on another type": "rules:\n  - id: a\n    type: reference\n    sources: [{select: a, attr: href}]\n    forbid-url: x\n    require-file: x.txt\n",
		"absolute on another type":     "rules:\n  - id: a\n    type: reference\n    sources: [{select: a, attr: href}]\n    forbid-url: x\n    absolute: true\n",
	} {
		_, err := Load([]byte(src))
		assert.Error(t, err, name)
	}
}

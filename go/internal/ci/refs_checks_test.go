package ci

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReciprocalAndSitemapCoverageAcrossPages(t *testing.T) {
	var base string
	mux := http.NewServeMux()
	page := func(path string, alternates ...string) {
		html := "<html><head>"
		var htmlSb17 strings.Builder
		for _, a := range alternates {
			fmt.Fprintf(&htmlSb17, `<link rel="alternate" hreflang="%s" href="%s">`, a, "/"+map[string]string{"de-CH": "de", "fr-CH": "fr"}[a]+"/a")
		}
		html += htmlSb17.String()
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, html+"</head></html>")
		})
	}
	page("/de/a", "de-CH", "fr-CH")
	page("/fr/a", "fr-CH")
	sitemap := func(path string, locs ...string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, "<urlset>")
			for _, l := range locs {
				fmt.Fprintf(w, "<url><loc>%s%s</loc></url>", base, l)
			}
			fmt.Fprint(w, "</urlset>")
		})
	}
	mux.HandleFunc("/sitemap_index.xml", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `<sitemapindex><sitemap><loc>%[1]s/sitemap-de.xml</loc></sitemap><sitemap><loc>%[1]s/sitemap-fr.xml</loc></sitemap></sitemapindex>`, base)
	})
	sitemap("/sitemap-de.xml", "/de/a")
	sitemap("/sitemap-fr.xml", "/fr/a", "/fr/ghost")
	srv := serve(t, mux)
	base = srv.URL

	rules := loadChecks(t, `
probes: ['/sitemap_index.xml']
rules:
  - id: back
    type: reciprocal
    key: hreflang
    sources: [{select: 'link[rel=alternate][hreflang]', attr: href}]
  - id: cover
    type: sitemap-coverage
    key: hreflang
    key-regex: '^([a-z]{2})-'
    sitemaps: '/sitemap-{key}\.xml$'
    sources: [{select: 'link[rel=alternate][hreflang]', attr: href}]
`)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/de/a", srv.URL + "/fr/a"}, ValidateOptions{Checks: rules, BaseURL: srv.URL})
	got := byURL(results)

	assert.Empty(t, messagesOf(got[srv.URL+"/de/a"], "back"))
	assert.Equal(t, []string{srv.URL + "/de/a references it as fr-CH, it does not reference " + srv.URL + "/de/a back"}, messagesOf(got[srv.URL+"/fr/a"], "back"))
	assert.Contains(t, got[srv.URL+"/fr/a"].Ran, "back")

	assert.Empty(t, messagesOf(got[srv.URL+"/de/a"], "cover"))
	assert.Empty(t, messagesOf(got[srv.URL+"/fr/a"], "cover"))
	probe := got[srv.URL+"/sitemap_index.xml"]
	require.Equal(t, []string{"lists " + srv.URL + "/fr/ghost, which no page of the run references for this sitemap"}, messagesOf(probe, "cover"))
	assert.Equal(t, srv.URL+"/sitemap-fr.xml", probe.Checks[0].URL)
}

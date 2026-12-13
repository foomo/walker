package ci

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSitemapTargets(t *testing.T) {
	var base string
	mux := http.NewServeMux()
	mux.HandleFunc("/index.xml", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `<sitemapindex><sitemap><loc>%[1]s/de.xml</loc></sitemap><sitemap><loc>%[1]s/fr.xml</loc></sitemap></sitemapindex>`, base)
	})
	mux.HandleFunc("/de.xml", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `<urlset><url><loc>%[1]s/de/a</loc></url><url><loc>%[1]s/de/b</loc></url><url><loc>%[1]s/de/c</loc></url></urlset>`, base)
	})
	mux.HandleFunc("/fr.xml", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `<urlset><url><loc>%[1]s/fr/a</loc></url><url><loc>%[1]s/de/a</loc></url></urlset>`, base)
	})
	mux.HandleFunc("/gone.xml", http.NotFound)
	mux.HandleFunc("/page.html", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html></html>") })
	srv := serve(t, mux)
	base = srv.URL

	got, err := SitemapTargets(t.Context(), []string{srv.URL + "/index.xml"}, 0, ValidateOptions{})
	require.NoError(t, err)
	assert.Equal(t, []string{base + "/de/a", base + "/de/b", base + "/de/c", base + "/fr/a"}, got, "an index is followed, a url listed twice is kept once")

	got, err = SitemapTargets(t.Context(), []string{srv.URL + "/index.xml"}, 2, ValidateOptions{})
	require.NoError(t, err)
	assert.Equal(t, []string{base + "/de/a", base + "/de/b", base + "/fr/a"}, got, "sample keeps the first urls of each sitemap")

	_, err = SitemapTargets(t.Context(), []string{srv.URL + "/gone.xml"}, 0, ValidateOptions{})
	require.ErrorContains(t, err, "404")
	_, err = SitemapTargets(t.Context(), []string{srv.URL + "/page.html"}, 0, ValidateOptions{})
	assert.ErrorContains(t, err, "not a sitemap")
}

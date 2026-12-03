package ci

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProbesCheckSitemapsAndFollowTheIndex(t *testing.T) {
	var childLoads atomic.Int32
	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/sitemap_index.xml", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<sitemapindex><sitemap><loc>%s/de.xml</loc></sitemap></sitemapindex>`, srvURL)
	})
	mux.HandleFunc("/de.xml", func(w http.ResponseWriter, r *http.Request) {
		childLoads.Add(1)
		fmt.Fprint(w, `<urlset><url><loc>http://www.example.com/de/a</loc></url><url><loc>https://www.example.com/de/b</loc></url></urlset>`)
	})
	mux.HandleFunc("/gone.xml", http.NotFound)
	srv := serve(t, mux)
	srvURL = srv.URL

	checks := loadChecks(t, `
rules:
  - id: sitemap-https
    tags: [canonical]
    type: sitemap
    follow: true
    forbid-url: '^http://www\.'
  - id: sitemap-again
    type: sitemap
    follow: true
    forbid-url: 'example\.org'
`)
	results := Probes([]string{srv.URL + "/sitemap_index.xml", srv.URL + "/gone.xml"}, ValidateOptions{Checks: checks})
	require.Len(t, results, 2)

	index := results[0]
	require.Len(t, index.Checks, 1)
	assert.Equal(t, "sitemap-https", index.Checks[0].Rule)
	assert.Equal(t, srv.URL+"/de.xml", index.Checks[0].URL)
	assert.Contains(t, index.Checks[0].Message, "loc=http://www.example.com/de/a")
	assert.ElementsMatch(t, []string{"sitemap-https", "sitemap-again"}, index.Ran)
	assert.EqualValues(t, 1, childLoads.Load(), "a sitemap is loaded once however many rules follow it")

	assert.Empty(t, results[1].Ran, "a 404 is not parsed, status rules judge it")
}

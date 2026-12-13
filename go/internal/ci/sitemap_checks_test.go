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
	mux.HandleFunc("/sitemap_index.xml", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `<sitemapindex><sitemap><loc>%s/de.xml</loc></sitemap></sitemapindex>`, srvURL)
	})
	mux.HandleFunc("/de.xml", func(w http.ResponseWriter, _ *http.Request) {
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
	results := Probes(t.Context(), []string{srv.URL + "/sitemap_index.xml", srv.URL + "/gone.xml"}, ValidateOptions{Checks: checks})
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

func TestProbesCheckTheBodyOfRobotsTxt(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "User-agent: *\nDisallow: /\n")
	})
	mux.HandleFunc("/old/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/robots.txt", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/sitemap_index.xml", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<sitemapindex/>`)
	})
	srv := serve(t, mux)
	gone := serve(t, http.NotFoundHandler())

	checks := loadChecks(t, `
rules:
  - id: robots-open
    type: robots-file
    require-sitemap: '/sitemap_index\.xml$'
    deny-all: false
`)
	results := Probes(t.Context(), []string{srv.URL + "/robots.txt", srv.URL + "/old/robots.txt", srv.URL + "/sitemap_index.xml", gone.URL + "/robots.txt"}, ValidateOptions{Checks: checks})
	require.Len(t, results, 4)

	assert.Equal(t, []string{"robots-open"}, results[0].Ran)
	messages := make([]string, 0, len(results[0].Checks))
	for _, f := range results[0].Checks {
		messages = append(messages, f.Message)
	}
	assert.Contains(t, messages, "robots.txt disallows / for *")
	assert.Contains(t, messages[0], "no Sitemap line matches")

	assert.Empty(t, results[1].Ran, "a probe that redirects is judged by the redirect rules, the file once where it is served")
	assert.Empty(t, results[2].Ran, "a sitemap is not a robots.txt")
	assert.Empty(t, results[2].Checks)

	require.Len(t, results[3].Checks, 1)
	assert.Equal(t, "robots.txt answered 404", results[3].Checks[0].Message)
}

func TestProbeWithATruncatedBodyIsAnError(t *testing.T) {
	srv := serve(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		fmt.Fprint(buf, "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: 200\r\n\r\nUser-agent: *\nAllow: /\n")
		_ = buf.Flush()
	}))
	checks := loadChecks(t, `
rules:
  - id: robots-open
    type: robots-file
    deny-all: false
  - id: served
    type: status
    expect: 200
`)
	results := Probes(t.Context(), []string{srv.URL + "/robots.txt"}, ValidateOptions{Checks: checks})
	require.Len(t, results, 1)

	assert.Equal(t, StateError, results[0].State, "half a file is not judged as if it were the file")
	assert.Contains(t, results[0].Reason, "EOF")
	assert.Equal(t, []string{"served"}, results[0].Ran, "the response is judged, the body is not")
	assert.Empty(t, results[0].Checks)
}

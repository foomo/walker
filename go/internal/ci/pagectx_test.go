package ci

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func respond(status int, headers map[string]string, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}
}

func findingRules(r PageResult) []string {
	out := make([]string, 0, len(r.Checks))
	for _, f := range r.Checks {
		out = append(out, f.Rule)
	}
	return out
}

func TestErrorPagesAreJudgedByOnStatus(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/gone", respond(404, nil, `<html><head><link rel="canonical" href="/other"></head></html>`))
	mux.HandleFunc("/clean-gone", respond(410, nil, `<html><head><link rel="canonical" href="/clean-gone"></head></html>`))
	mux.HandleFunc("/boom", respond(500, nil, `<html><head><link rel="canonical" href="/other"></head></html>`))
	mux.HandleFunc("/ok", respond(200, nil, `<html><head><link rel="canonical" href="/other"></head></html>`))
	srv := serve(t, mux)
	rules := loadChecks(t, `rules:
  - id: error-pages-have-no-foreign-canonical
    type: reference
    self: true
    on-status: [404, 410]
    sources:
      - {select: 'link[rel=canonical]', attr: href}
`)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/gone", srv.URL + "/clean-gone", srv.URL + "/boom", srv.URL + "/ok"}, ValidateOptions{Checks: rules})
	require.Len(t, results, 4)

	assert.Equal(t, []string{"error-pages-have-no-foreign-canonical"}, findingRules(results[0]))
	assert.Equal(t, srv.URL+"/gone", results[0].Checks[0].URL)
	assert.Equal(t, StateError, results[0].State, "a 404 page stays an error")
	assert.Contains(t, results[0].Ran, "error-pages-have-no-foreign-canonical")

	assert.Empty(t, results[1].Checks)
	assert.Contains(t, results[1].Ran, "error-pages-have-no-foreign-canonical")

	assert.Empty(t, results[2].Checks, "500 is not listed")
	assert.Empty(t, results[2].Ran)
	assert.Empty(t, results[3].Checks, "a 200 page is unaffected")
	assert.Empty(t, results[3].Ran)
}

func TestRedirectBodiesAreJudgedByOnStatus(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/old", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Location", "/new")
		w.WriteHeader(http.StatusMovedPermanently)
		fmt.Fprint(w, `<html><head><link rel="canonical" href="/elsewhere"></head></html>`)
	})
	mux.HandleFunc("/new", respond(200, nil, `<html><head></head></html>`))
	srv := serve(t, mux)
	rules := loadChecks(t, `rules:
  - id: redirect-has-no-canonical
    type: reference
    self: true
    on-status: [3xx]
    sources:
      - {select: 'link[rel=canonical]', attr: href}
`)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/old", srv.URL + "/new"}, ValidateOptions{Checks: rules})
	assert.Equal(t, []string{"redirect-has-no-canonical"}, findingRules(results[0]))
	assert.Equal(t, srv.URL+"/old", results[0].Checks[0].URL)
	assert.Equal(t, StateChecked, results[0].State)
	assert.Empty(t, results[1].Checks)
}

func TestWhenRobotsAndIndexableOnPages(t *testing.T) {
	var mu sync.Mutex
	robotsHits := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		robotsHits++
		mu.Unlock()
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "User-agent: *\nDisallow: /private/\n")
	})
	canonical := `<html><head><link rel="canonical" href="/other"></head></html>`
	mux.HandleFunc("/private/a", respond(200, nil, canonical))
	mux.HandleFunc("/private/b", respond(200, nil, canonical))
	mux.HandleFunc("/public/a", respond(200, nil, canonical))
	mux.HandleFunc("/hidden", respond(200, map[string]string{"X-Robots-Tag": "noindex"}, canonical))
	srv := serve(t, mux)
	rules := loadChecks(t, `rules:
  - id: blocked-pages-have-no-foreign-canonical
    type: reference
    self: true
    when: {robots: disallowed}
    sources: [{select: 'link[rel=canonical]', attr: href}]
  - id: noindex-pages-have-no-foreign-canonical
    type: reference
    self: true
    when: {indexable: false}
    sources: [{select: 'link[rel=canonical]', attr: href}]
`)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/private/a", srv.URL + "/private/b", srv.URL + "/public/a", srv.URL + "/hidden"}, ValidateOptions{Checks: rules})
	assert.Equal(t, []string{"blocked-pages-have-no-foreign-canonical"}, findingRules(results[0]))
	assert.Equal(t, []string{"blocked-pages-have-no-foreign-canonical"}, findingRules(results[1]))
	assert.Empty(t, results[2].Checks)
	assert.Equal(t, []string{"noindex-pages-have-no-foreign-canonical"}, findingRules(results[3]))
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, 1, robotsHits, "robots.txt is read once per host")
}

func TestHeaderSourceOnPages(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/a", respond(200, map[string]string{"Link": `</a>; rel="canonical"`}, `<html><head><link rel="canonical" href="/a"></head></html>`))
	mux.HandleFunc("/b", respond(200, map[string]string{"Link": `</other>; rel="canonical"`}, `<html><head><link rel="canonical" href="/b"></head></html>`))
	srv := serve(t, mux)
	rules := loadChecks(t, `rules:
  - id: link-header-agrees
    type: equal
    normalize: [url]
    optional: true
    sources:
      - {header: Link, regex: '<([^>]+)>;\s*rel="?canonical'}
      - {select: 'link[rel=canonical]', attr: href}
`)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/a", srv.URL + "/b"}, ValidateOptions{Checks: rules})
	assert.Empty(t, results[0].Checks, strings.Join(findingRules(results[0]), ","))
	assert.Equal(t, []string{"link-header-agrees"}, findingRules(results[1]))
}

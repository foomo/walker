package crawler

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pageShop(status int, headers map[string]string, body string) http.RoundTripper {
	return roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/robots.txt" {
			return &http.Response{StatusCode: 200, Request: req, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("User-agent: *\nDisallow: /blocked\n"))}, nil
		}
		resp := &http.Response{StatusCode: status, Request: req, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader(body))}
		for k, v := range headers {
			resp.Header.Set(k, v)
		}
		return resp, nil
	})
}

func TestScrapeJudgesPagesByStatusAndHeaders(t *testing.T) {
	rules, err := sitecheck.Load([]byte(`
rules:
  - id: error-pages-have-no-foreign-canonical
    type: reference
    self: true
    on-status: [404]
    sources: [{select: 'link[rel=canonical]', attr: href}]
  - id: has-title
    type: count
    select: [title]
    count: 1
  - id: noindex-pages-have-no-foreign-canonical
    type: reference
    self: true
    when: {indexable: false}
    sources: [{select: 'link[rel=canonical]', attr: href}]
`))
	require.NoError(t, err)
	foreign := `<html><head><link rel="canonical" href="https://www.shop.test/other"></head></html>`

	notFound := scrapeShop(t, pageShop(404, nil, foreign), rules, "https://www.shop.test/gone")
	assert.Equal(t, []string{"error-pages-have-no-foreign-canonical"}, notFound.RulesRun)
	require.Len(t, notFound.Checks, 1)
	assert.Equal(t, "error-pages-have-no-foreign-canonical", notFound.Checks[0].Rule)

	hidden := scrapeShop(t, pageShop(200, map[string]string{"X-Robots-Tag": "noindex"}, foreign), rules, "https://www.shop.test/hidden")
	assert.ElementsMatch(t, []string{"has-title", "noindex-pages-have-no-foreign-canonical"}, hidden.RulesRun)
}

func TestScrapeReadsRobotsForWhenRobots(t *testing.T) {
	rules, err := sitecheck.Load([]byte(`
rules:
  - id: blocked
    type: count
    select: [h1]
    count: 1
    when: {robots: disallowed}
`))
	require.NoError(t, err)
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "User-agent: *\nDisallow: /blocked\n")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html><body></body></html>")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	robots := newChecksRobots("test")
	run := func(path string) []string {
		baseURL, err := url.Parse(srv.URL + path)
		require.NoError(t, err)
		pool := newClientPool(1, "test", false, false)
		chanResult := make(chan scrapeResultAndClient, 1)
		scrape(pool.clients[0], baseURL.String(), baseURL, "", nil, nil, nil, rules, robots, chanResult)
		return (<-chanResult).result.RulesRun
	}
	assert.Equal(t, []string{"blocked"}, run("/blocked/page"))
	assert.Empty(t, run("/open"))
}

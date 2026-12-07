package crawler

import (
	"crypto/tls"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// shop answers http://shop.test/ with a redirect to https://www.shop.test/ and
// serves a page there over h2 and TLS 1.3, without needing a port
func shop(hstsOnPage bool) http.RoundTripper {
	return roundTripFunc(func(req *http.Request) (*http.Response, error) {
		resp := &http.Response{Request: req, Header: http.Header{}, Proto: "HTTP/1.1", Body: io.NopCloser(strings.NewReader(""))}
		resp.Header.Set("X-Other", "not wanted")
		if req.URL.Scheme == "http" {
			resp.StatusCode = http.StatusMovedPermanently
			resp.Header.Set("Location", "https://www.shop.test/")
			return resp, nil
		}
		resp.StatusCode = http.StatusOK
		resp.Proto = "HTTP/2.0"
		resp.TLS = &tls.ConnectionState{Version: tls.VersionTLS13, NegotiatedProtocol: "h2"}
		resp.Header.Set("Content-Type", "text/html; charset=utf-8")
		if hstsOnPage {
			resp.Header.Set("Strict-Transport-Security", "max-age=31536000")
		}
		resp.Body = io.NopCloser(strings.NewReader(`<html><head><title>t</title></head><body><img src="http://img.shop.test/a.jpg"></body></html>`))
		return resp, nil
	})
}

const shopRules = `
rules:
  - id: hsts-https
    tags: [Req-01.1]
    type: header
    name: Strict-Transport-Security
    when: {hop: any, scheme: https}
    count: 1
  - id: hsts-not-on-http
    type: header
    name: Strict-Transport-Security
    when: {hop: any, scheme: http}
    count: 0
  - id: h2
    type: proto
    expect: HTTP/2.0
  - id: mixed
    tags: [Req-03.5]
    type: subresource-scheme
    forbid: http
`

func scrapeShop(t *testing.T, rt http.RoundTripper, checks *sitecheck.Rules, base string) vo.ScrapeResult {
	t.Helper()
	baseURL, err := url.Parse(base)
	require.NoError(t, err)
	pool := newClientPool(1, "test", false, checks != nil && checks.NeedsHTTP2())
	pool.clients[0].client.Transport = rt
	chanResult := make(chan scrapeResultAndClient, 1)
	scrape(pool.clients[0], baseURL.String(), baseURL, "", nil, nil, nil, checks, nil, chanResult)
	return (<-chanResult).result
}

func loadShopRules(t *testing.T) *sitecheck.Rules {
	t.Helper()
	rules, err := sitecheck.Load([]byte(shopRules))
	require.NoError(t, err)
	return rules
}

func TestScrapeRecordsEvidenceOfEveryHop(t *testing.T) {
	result := scrapeShop(t, shop(true), loadShopRules(t), "http://shop.test/")
	require.Empty(t, result.Error)
	require.NotNil(t, result.Evidence)
	require.Len(t, result.Evidence.Hops, 2)

	first, last := result.Evidence.Hops[0], result.Evidence.Hops[1]
	assert.Equal(t, "http://shop.test/", first.URL)
	assert.Equal(t, http.StatusMovedPermanently, first.Status)
	assert.Equal(t, "HTTP/1.1", first.Proto)
	assert.Empty(t, first.TLSVersion)

	assert.Equal(t, "https://www.shop.test/", last.URL)
	assert.Equal(t, "HTTP/2.0", last.Proto)
	assert.Equal(t, "1.3", last.TLSVersion)
	assert.Equal(t, "h2", last.ALPN)
	assert.Equal(t, []string{"max-age=31536000"}, last.Headers["Strict-Transport-Security"])
}

func TestScrapeKeepsOnlyTheHeadersRulesName(t *testing.T) {
	result := scrapeShop(t, shop(true), loadShopRules(t), "http://shop.test/")
	require.NotNil(t, result.Evidence)
	for _, h := range result.Evidence.Hops {
		assert.NotContains(t, h.Headers, "X-Other")
		assert.NotContains(t, h.Headers, "Location")
	}
}

func TestScrapeEvaluatesTheRules(t *testing.T) {
	clean := scrapeShop(t, shop(true), loadShopRules(t), "http://shop.test/")
	require.Len(t, clean.Checks, 1, "only the mixed content finding")
	assert.Equal(t, "mixed", clean.Checks[0].Rule)
	assert.Equal(t, []string{"Req-03.5"}, clean.Checks[0].Tags)
	assert.Equal(t, "https://www.shop.test/", clean.Checks[0].URL)
	assert.Contains(t, clean.Checks[0].Message, "img src=http://img.shop.test/a.jpg")

	broken := scrapeShop(t, shop(false), loadShopRules(t), "http://shop.test/")
	var ids []string
	for _, f := range broken.Checks {
		ids = append(ids, f.Rule)
	}
	assert.ElementsMatch(t, []string{"hsts-https", "mixed"}, ids)
}

func TestScrapeWithoutChecksRecordsNothing(t *testing.T) {
	result := scrapeShop(t, shop(true), nil, "http://shop.test/")
	require.Empty(t, result.Error)
	assert.Nil(t, result.Evidence)
	assert.Empty(t, result.Checks)
}

func TestScrapeEvidenceHasNoCredentials(t *testing.T) {
	result := scrapeShop(t, shop(true), loadShopRules(t), "http://user:secret@shop.test/")
	require.NotNil(t, result.Evidence)
	for _, h := range result.Evidence.Hops {
		assert.NotContains(t, h.URL, "secret")
	}
	for _, f := range result.Checks {
		assert.NotContains(t, f.URL, "secret")
	}
}

func TestClientPoolOffersHTTP2OnlyOnRequest(t *testing.T) {
	transport := func(http2 bool) *http.Transport {
		return newClientPool(1, "test", false, http2).clients[0].client.Transport.(*http.Transport)
	}
	assert.False(t, transport(false).ForceAttemptHTTP2)
	assert.True(t, transport(true).ForceAttemptHTTP2)
}

func TestScrapeRecordsTheHostsForTheHostRules(t *testing.T) {
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		resp := &http.Response{Request: req, StatusCode: 200, Header: http.Header{}, Proto: "HTTP/1.1"}
		resp.Header.Set("Content-Type", "text/html")
		resp.Body = io.NopCloser(strings.NewReader(`<html><body><img src="https://img.shop.test/a.jpg"><a href="https://nav.shop.test/">x</a></body></html>`))
		return resp, nil
	})
	withHostRule, err := sitecheck.Load([]byte("rules:\n  - id: tls\n    type: tls\n    accept: ['1.2']\n"))
	require.NoError(t, err)
	result := scrapeShop(t, rt, withHostRule, "https://www.shop.test/")
	assert.Equal(t, []string{"img.shop.test", "www.shop.test"}, result.Hosts)

	result = scrapeShop(t, rt, loadShopRules(t), "https://www.shop.test/")
	assert.Empty(t, result.Hosts, "no host rule, nothing to collect")
}

func TestScrapeRecordsWhichRulesRan(t *testing.T) {
	result := scrapeShop(t, shop(true), loadShopRules(t), "http://shop.test/")
	assert.Equal(t, []string{"hsts-https", "hsts-not-on-http", "h2", "mixed"}, result.RulesRun)

	assert.Empty(t, scrapeShop(t, shop(true), nil, "http://shop.test/").RulesRun)
}

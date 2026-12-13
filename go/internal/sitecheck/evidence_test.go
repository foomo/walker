package sitecheck

import (
	"crypto/tls"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func redirecting(hops int) http.RoundTripper {
	return roundTripFunc(func(req *http.Request) (*http.Response, error) {
		resp := &http.Response{Request: req, Header: http.Header{}, Proto: "HTTP/1.1", Body: io.NopCloser(strings.NewReader(""))}
		resp.Header.Set("X-Other", "dropped")
		resp.Header.Set("Strict-Transport-Security", "max-age=1")
		if n := len(req.URL.Path); n <= hops {
			resp.StatusCode = http.StatusFound
			resp.Header.Set("Location", req.URL.Path+"x")
			return resp, nil
		}
		resp.StatusCode = http.StatusOK
		return resp, nil
	})
}

func TestBuildEvidenceWalksTheRedirectChain(t *testing.T) {
	client := &http.Client{Transport: redirecting(2)}
	resp, err := client.Get("http://user:secret@a.test/")
	require.NoError(t, err)

	ev := BuildEvidence(resp, []string{"Strict-Transport-Security"})
	require.Len(t, ev.Hops, 3)
	assert.Equal(t, "http://user:xxxxx@a.test/", ev.Hops[0].URL)
	assert.Equal(t, http.StatusFound, ev.Hops[0].Status)
	assert.Equal(t, http.StatusOK, ev.Hops[2].Status)
	for _, h := range ev.Hops {
		assert.Equal(t, []string{"max-age=1"}, h.Headers["Strict-Transport-Security"])
		assert.NotContains(t, h.Headers, "X-Other")
		assert.NotContains(t, h.URL, "secret")
	}
}

func TestBuildEvidenceDescribesTLS(t *testing.T) {
	u, _ := url.Parse("https://a.test/")
	resp := &http.Response{
		Request:    &http.Request{URL: u},
		StatusCode: http.StatusOK,
		Proto:      "HTTP/2.0",
		Header:     http.Header{},
		TLS:        &tls.ConnectionState{Version: tls.VersionTLS13, NegotiatedProtocol: "h2"},
	}
	hop := BuildEvidence(resp, nil).Hops[0]
	assert.Equal(t, "HTTP/2.0", hop.Proto)
	assert.Equal(t, "1.3", hop.TLSVersion)
	assert.Equal(t, "h2", hop.ALPN)
}

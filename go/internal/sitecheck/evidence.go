package sitecheck

import (
	"crypto/tls"
	"net/http"
	"slices"
	"strings"

	"github.com/foomo/walker/go/internal/vo"
)

// hopOf describes a response with all its headers, BuildEvidence drops the ones
// no rule reads. The url is redacted, it ends up in results.
func hopOf(resp *http.Response) vo.Hop {
	hop := vo.Hop{
		URL:     resp.Request.URL.Redacted(),
		Status:  resp.StatusCode,
		Proto:   resp.Proto,
		Headers: resp.Header.Clone(),
	}
	if resp.TLS != nil {
		hop.TLSVersion = strings.TrimPrefix(tls.VersionName(resp.TLS.Version), "TLS ")
		hop.ALPN = resp.TLS.NegotiatedProtocol
	}
	return hop
}

// BuildEvidence describes the response and the redirects that led to it, in
// the order of the requests. net/http keeps the response that caused a redirect
// in the next request, so this works for any client. headers are the canonical
// names to keep, see Rules.HeaderNames.
func BuildEvidence(resp *http.Response, headers []string) *vo.ResponseEvidence {
	hops := []vo.Hop{hopOf(resp)}
	for req := resp.Request; req.Response != nil && req.Response.Request != nil; req = req.Response.Request {
		hops = append(hops, hopOf(req.Response))
	}
	slices.Reverse(hops)
	for i := range hops {
		kept := map[string][]string{}
		for _, name := range headers {
			if values, ok := hops[i].Headers[name]; ok {
				kept[name] = values
			}
		}
		hops[i].Headers = kept
	}
	return &vo.ResponseEvidence{Hops: hops}
}

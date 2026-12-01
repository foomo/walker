package crawler

import (
	"crypto/tls"
	"net/http"
	"strings"

	"github.com/foomo/walker/go/internal/vo"
)

type contextKeyHops struct{}

func hopsFromRequest(r *http.Request) []vo.Hop {
	if hops, ok := r.Context().Value(contextKeyHops{}).([]vo.Hop); ok {
		return hops
	}
	return nil
}

// hopOf describes a response with all its headers, buildEvidence drops the ones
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

// buildEvidence collects the hops of the request that produced resp, the
// redirects first. headers are the canonical names to keep.
func buildEvidence(resp *http.Response, headers []string) *vo.ResponseEvidence {
	hops := append(append([]vo.Hop{}, hopsFromRequest(resp.Request)...), hopOf(resp))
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

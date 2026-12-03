package sitecheck

import (
	"testing"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProto(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: h2\n    tags: [Req-02.1]\n    type: proto\n    expect: HTTP/2.0\n")
	assert.Empty(t, r.EvaluateResponse(evidence(hop("https://a/", 200)), "page"))

	h1 := hop("https://a/", 200)
	h1.Proto = "HTTP/1.1"
	findings := r.EvaluateResponse(evidence(h1), "page")
	require.Len(t, findings, 1)
	assert.Equal(t, []string{"Req-02.1"}, findings[0].Tags)
	assert.Contains(t, findings[0].Message, "HTTP/1.1, want HTTP/2.0")
}

func TestProto_ListOfProtocols(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: p\n    type: proto\n    expect: [HTTP/2.0, HTTP/3.0]\n")
	assert.Empty(t, r.EvaluateResponse(evidence(hop("https://a/", 200)), "page"))
}

func TestStatus(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: ok\n    type: status\n    expect: [200, 3xx]\n")
	assert.Empty(t, r.EvaluateResponse(evidence(hop("https://a/", 200)), "page"))
	assert.Empty(t, r.EvaluateResponse(evidence(hop("https://a/", 302)), "page"))

	findings := r.EvaluateResponse(evidence(hop("https://a/gone", 403)), "page")
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "status 403, want 200 or 3xx")
}

func TestRedirect(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: to-https\n    type: redirect\n    from: http\n    to: https\n    hops: 1\n    code: 301\n")
	clean := evidence(hop("http://www.example.com/", 301), hop("https://www.example.com/", 200))
	assert.Empty(t, r.EvaluateResponse(clean, "probe"))

	tests := []struct {
		name string
		ev   vo.ResponseEvidence
		want string
	}{
		{"two hops", evidence(hop("http://example.com/", 301), hop("https://example.com/", 301), hop("https://www.example.com/", 200)), "2 redirects, want 1"},
		{"temporary", evidence(hop("http://example.com/", 302), hop("https://example.com/", 200)), "first redirect is 302, want 301"},
		{"stays on http", evidence(hop("http://example.com/", 301), hop("http://www.example.com/", 200)), "ends on http, want https"},
		{"no redirect", evidence(hop("http://example.com/", 200)), "0 redirects, want 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings := r.EvaluateResponse(tt.ev, "probe")
			require.NotEmpty(t, findings)
			var msgs []string
			for _, f := range findings {
				msgs = append(msgs, f.Message)
			}
			assert.Contains(t, msgs, tt.want)
			assert.Equal(t, tt.ev.Hops[0].URL, findings[0].URL, "finding points at the start URL")
		})
	}
}

func TestRedirect_OnlyForTheStartScheme(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: to-https\n    type: redirect\n    from: http\n    to: https\n    hops: 1\n")
	assert.Empty(t, r.EvaluateResponse(evidence(hop("https://a/", 200)), "page"))
}

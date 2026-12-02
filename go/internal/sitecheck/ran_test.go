package sitecheck

import (
	"context"
	"net"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckResponseSaysWhichRulesHadSomethingToCheck(t *testing.T) {
	r := mustLoad(t, `
rules:
  - {id: https-hsts, type: header, name: Strict-Transport-Security, count: 1, when: {hop: any, scheme: https}}
  - {id: http-only, type: header, name: X-Missing, count: 0, when: {scheme: http}}
  - {id: probe-only, type: header, name: X-Missing, count: 1, when: {kind: probe}}
  - {id: starts-on-http, type: redirect, from: http, to: https}
  - {id: ok, type: status, expect: 200}
  - {id: failing, type: header, name: X-Missing, count: 1}
`)
	out := r.CheckResponse(evidence(hop("https://www.shop.test/", 200, hsts)), KindPage)
	assert.Equal(t, []string{"https-hsts", "ok", "failing"}, out.Ran,
		"not the rule for http hops, not the probe rule on a page, not a redirect rule for a chain that starts on https")
	require.Len(t, out.Findings, 1)
	assert.Equal(t, "failing", out.Findings[0].Rule)

	probe := r.CheckResponse(evidence(hop("http://shop.test/", 301), hop("https://www.shop.test/", 200, hsts)), KindProbe)
	assert.Equal(t, []string{"https-hsts", "probe-only", "starts-on-http", "ok", "failing"}, probe.Ran,
		"http-only looks at the final hop, which is https")
}

func TestEvaluateResponseKeepsReturningOnlyFindings(t *testing.T) {
	r := mustLoad(t, "rules:\n  - {id: failing, type: header, name: X-Missing, count: 1}\n")
	assert.Equal(t, r.CheckResponse(evidence(hop("https://a/", 200)), KindPage).Findings, r.EvaluateResponse(evidence(hop("https://a/", 200)), KindPage))
}

func TestCheckDocumentSaysWhichRulesRan(t *testing.T) {
	r := mustLoad(t, `
decisions: {strict: false}
rules:
  - {id: mixed, type: subresource-scheme, forbid: http}
  - {id: links, type: link-scheme, forbid: http}
  - {id: off, type: subresource-scheme, forbid: http, enabled-if: strict}
  - {id: not-a-document-rule, type: status, expect: 200}
`)
	page, _ := url.Parse("https://www.shop.test/")
	out := r.CheckDocument(parseDoc(t, `<html><body><img src="https://img.shop.test/a.jpg"></body></html>`), page)
	assert.Equal(t, []string{"mixed", "links"}, out.Ran, "a rule that finds nothing has still passed")
	assert.Empty(t, out.Findings)
}

func TestHostCheckSaysWhichRulesRan(t *testing.T) {
	r := mustLoad(t, `
rules:
  - {id: tls, type: tls, accept: ["1.2"]}
  - {id: h2, type: proto, scope: host, expect: h2}
  - {id: not-a-host-rule, type: status, expect: 200}
`)
	p := HostProber{Dial: func(context.Context, string, string) (net.Conn, error) { return nil, assert.AnError }}
	out := p.Check(context.Background(), r, "www.shop.test")
	assert.Equal(t, []string{"tls", "h2"}, out.Ran, "an unreachable host is a failed rule, not a skipped one")
	assert.Len(t, out.Findings, 2)
	assert.Equal(t, out.Findings, p.Probe(context.Background(), r, "www.shop.test"))
}

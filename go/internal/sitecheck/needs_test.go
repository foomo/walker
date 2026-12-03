package sitecheck

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHeaderNames(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: a
    type: header
    name: strict-transport-security
    count: 1
  - id: b
    type: header
    name: Strict-Transport-Security
    contains: x
  - id: c
    type: header
    name: Alt-Svc
    count: 1
  - id: d
    type: status
    expect: 200
    when: {content-type: text/html}
`)
	assert.Equal(t, []string{"Alt-Svc", "Content-Type", "Strict-Transport-Security"}, r.HeaderNames())
}

func TestHeaderNames_NoRulesNeedNoHeaders(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: a\n    type: status\n    expect: 200\n")
	assert.Empty(t, r.HeaderNames())
}

func TestNeedsHTTP2(t *testing.T) {
	proto := "rules:\n  - id: a\n    type: proto\n    expect: HTTP/2.0\n"
	assert.True(t, mustLoad(t, proto).NeedsHTTP2())
	assert.False(t, mustLoad(t, proto+"    scope: host\n").NeedsHTTP2(), "a host rule probes on its own")
	assert.False(t, mustLoad(t, "rules:\n  - id: a\n    type: status\n    expect: 200\n").NeedsHTTP2())
	assert.False(t, mustLoad(t, "decisions: {h2: false}\n"+proto+"    enabled-if: h2\n").NeedsHTTP2())
}

func TestActive(t *testing.T) {
	r := mustLoad(t, `
decisions: {preload: false}
rules:
  - id: hsts
    tags: [Req-01.1]
    type: header
    name: X
    count: 1
  - id: off
    type: header
    name: X
    count: 1
    enabled-if: preload
  - id: mixed
    type: subresource-scheme
    forbid: http
  - id: tls
    tags: [Req-03.1]
    type: tls
    accept: ["1.2"]
  - id: h2-host
    type: proto
    scope: host
    expect: h2
`)
	assert.Equal(t, []RuleInfo{
		{ID: "hsts", Tags: []string{"Req-01.1"}, Type: "header"},
		{ID: "mixed", Type: "subresource-scheme"},
		{ID: "tls", Tags: []string{"Req-03.1"}, Type: "tls"},
		{ID: "h2-host", Type: "proto"},
	}, r.Active())
}

func TestHeaderNamesIncludeWhenHeaders(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: a\n    type: header\n    name: X-Need\n    count: 1\n    when: {header: [{name: cache-control, not-regex: 'no-cache'}]}\n  - id: b\n    type: status\n    expect: ['200']\n    when: {header: [{name: etag, absent: true}]}\n")
	assert.Equal(t, []string{"Cache-Control", "Etag", "X-Need"}, r.HeaderNames())
}

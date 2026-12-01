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

package sitecheck

import (
	"net/http"
	"strings"
	"testing"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mustLoad(t *testing.T, src string) *Rules {
	t.Helper()
	r, err := Load([]byte(src))
	require.NoError(t, err)
	return r
}

func hop(url string, status int, headers ...string) vo.Hop {
	h := http.Header{}
	for _, line := range headers {
		name, value, _ := strings.Cut(line, ": ")
		h.Add(name, value)
	}
	return vo.Hop{URL: url, Status: status, Proto: "HTTP/2.0", Headers: h}
}

func evidence(hops ...vo.Hop) vo.ResponseEvidence {
	return vo.ResponseEvidence{Hops: hops}
}

const hsts = "Strict-Transport-Security: max-age=31536000"

func TestHeader_Count(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: hsts-once
    tags: [AC-01.2]
    type: header
    name: Strict-Transport-Security
    count: 1
`)
	ok := r.EvaluateResponse(evidence(hop("https://www.manor.ch/", 200, hsts)), "page")
	assert.Empty(t, ok)

	findings := r.EvaluateResponse(evidence(hop("https://www.manor.ch/", 200, hsts, hsts)), "page")
	require.Len(t, findings, 1)
	assert.Equal(t, "hsts-once", findings[0].Rule)
	assert.Equal(t, []string{"AC-01.2"}, findings[0].Tags)
	assert.Equal(t, vo.ValidationLevelError, findings[0].Level)
	assert.Equal(t, "https://www.manor.ch/", findings[0].URL)
	assert.Contains(t, findings[0].Message, "2 header lines, want 1")
}

func TestHeader_NameIsCaseInsensitive(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: a
    type: header
    name: strict-transport-security
    count: 1
`)
	assert.Empty(t, r.EvaluateResponse(evidence(hop("https://a/", 200, hsts)), "page"))
}

func TestHeader_Value(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: hsts-age
    type: header
    name: Strict-Transport-Security
    value: {regex: '^max-age=(\d+)', min: 31536000}
`)
	assert.Empty(t, r.EvaluateResponse(evidence(hop("https://a/", 200, hsts+"; includeSubDomains")), "page"))

	low := r.EvaluateResponse(evidence(hop("https://a/", 200, "Strict-Transport-Security: max-age=300")), "page")
	require.Len(t, low, 1)
	assert.Contains(t, low[0].Message, "300 is below 31536000")

	nomatch := r.EvaluateResponse(evidence(hop("https://a/", 200, "Strict-Transport-Security: nonsense")), "page")
	require.Len(t, nomatch, 1)
	assert.Contains(t, nomatch[0].Message, "does not match")

	missing := r.EvaluateResponse(evidence(hop("https://a/", 200)), "page")
	require.Len(t, missing, 1)
	assert.Contains(t, missing[0].Message, "header missing")
}

func TestHeader_ContainsAndAbsentText(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: has
    type: header
    name: Strict-Transport-Security
    contains: includeSubDomains
  - id: hasnt
    type: header
    name: Strict-Transport-Security
    absent-text: preload
`)
	plain := r.EvaluateResponse(evidence(hop("https://a/", 200, hsts)), "page")
	require.Len(t, plain, 1)
	assert.Equal(t, "has", plain[0].Rule)

	preload := r.EvaluateResponse(evidence(hop("https://a/", 200, hsts+"; includeSubDomains; preload")), "page")
	require.Len(t, preload, 1)
	assert.Equal(t, "hasnt", preload[0].Rule)
}

func TestWhen_HopSelection(t *testing.T) {
	chain := evidence(
		hop("https://manor.ch/", 301),
		hop("https://www.manor.ch/", 200, hsts),
	)
	final := mustLoad(t, "rules:\n  - id: a\n    type: header\n    name: Strict-Transport-Security\n    count: 1\n")
	assert.Empty(t, final.EvaluateResponse(chain, "page"), "default is the final hop")

	any := mustLoad(t, "rules:\n  - id: a\n    type: header\n    name: Strict-Transport-Security\n    count: 1\n    when: {hop: any}\n")
	findings := any.EvaluateResponse(chain, "page")
	require.Len(t, findings, 1)
	assert.Equal(t, "https://manor.ch/", findings[0].URL)

	redirect := mustLoad(t, "rules:\n  - id: a\n    type: header\n    name: Strict-Transport-Security\n    count: 1\n    when: {hop: redirect}\n")
	assert.Len(t, redirect.EvaluateResponse(chain, "page"), 1)
}

func TestWhen_Filters(t *testing.T) {
	rule := func(when string) *Rules {
		return mustLoad(t, "rules:\n  - id: a\n    type: header\n    name: X-Missing\n    count: 1\n    when: {hop: any, "+when+"}\n")
	}
	chain := evidence(
		hop("http://www.manor.ch/", 301),
		hop("https://www.manor.ch/gone", 404, "Content-Type: text/html; charset=utf-8"),
	)
	tests := []struct {
		name string
		when string
		want int
	}{
		{"scheme http", "scheme: http", 1},
		{"scheme https", "scheme: https", 1},
		{"status class", "status: 3xx", 1},
		{"status code", "status: 404", 1},
		{"status code no match", "status: 500", 0},
		{"host glob", "host: '*.manor.ch'", 2},
		{"host no match", "host: other.ch", 0},
		{"content type prefix", "content-type: text/html", 1},
		{"content type no match", "content-type: image/", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Len(t, rule(tt.when).EvaluateResponse(chain, "page"), tt.want)
		})
	}
}

func TestWhen_Kind(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: a\n    type: header\n    name: X-Missing\n    count: 1\n    when: {kind: probe}\n")
	ev := evidence(hop("https://a/", 200))
	assert.Empty(t, r.EvaluateResponse(ev, "page"))
	assert.Len(t, r.EvaluateResponse(ev, "probe"), 1)
}

func TestDecisionsSwitchRules(t *testing.T) {
	src := func(preload string) string {
		return "decisions: {preload: " + preload + "}\nrules:\n" +
			"  - id: on\n    type: header\n    name: X-Missing\n    count: 1\n    enabled-if: preload\n" +
			"  - id: off\n    type: header\n    name: X-Missing\n    count: 1\n    disabled-if: preload\n"
	}
	ev := evidence(hop("https://a/", 200))

	yes := mustLoad(t, src("true")).EvaluateResponse(ev, "page")
	require.Len(t, yes, 1)
	assert.Equal(t, "on", yes[0].Rule)

	no := mustLoad(t, src("false")).EvaluateResponse(ev, "page")
	require.Len(t, no, 1)
	assert.Equal(t, "off", no[0].Rule)
}

func TestSeverityBecomesLevel(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: a\n    type: header\n    name: X-Missing\n    count: 1\n    severity: warning\n")
	findings := r.EvaluateResponse(evidence(hop("https://a/", 200)), "page")
	require.Len(t, findings, 1)
	assert.Equal(t, vo.ValidationLevelWarning, findings[0].Level)
}

func TestFindingsCarryAllTagsOfTheRule(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: a\n    tags: [AC-01.1, AC-01.2, security]\n    type: header\n    name: X-Missing\n    count: 1\n")
	findings := r.EvaluateResponse(evidence(hop("https://a/", 200)), "page")
	require.Len(t, findings, 1)
	assert.Equal(t, []string{"AC-01.1", "AC-01.2", "security"}, findings[0].Tags)
}

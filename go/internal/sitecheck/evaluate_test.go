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
    tags: [Req-01.2]
    type: header
    name: Strict-Transport-Security
    count: 1
`)
	ok := r.EvaluateResponse(evidence(hop("https://www.example.com/", 200, hsts)), "page")
	assert.Empty(t, ok)

	findings := r.EvaluateResponse(evidence(hop("https://www.example.com/", 200, hsts, hsts)), "page")
	require.Len(t, findings, 1)
	assert.Equal(t, "hsts-once", findings[0].Rule)
	assert.Equal(t, []string{"Req-01.2"}, findings[0].Tags)
	assert.Equal(t, vo.ValidationLevelError, findings[0].Level)
	assert.Equal(t, "https://www.example.com/", findings[0].URL)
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
		hop("https://example.com/", 301),
		hop("https://www.example.com/", 200, hsts),
	)
	final := mustLoad(t, "rules:\n  - id: a\n    type: header\n    name: Strict-Transport-Security\n    count: 1\n")
	assert.Empty(t, final.EvaluateResponse(chain, "page"), "default is the final hop")

	anyHop := mustLoad(t, "rules:\n  - id: a\n    type: header\n    name: Strict-Transport-Security\n    count: 1\n    when: {hop: any}\n")
	findings := anyHop.EvaluateResponse(chain, "page")
	require.Len(t, findings, 1)
	assert.Equal(t, "https://example.com/", findings[0].URL)

	redirect := mustLoad(t, "rules:\n  - id: a\n    type: header\n    name: Strict-Transport-Security\n    count: 1\n    when: {hop: redirect}\n")
	assert.Len(t, redirect.EvaluateResponse(chain, "page"), 1)
}

func TestWhen_Filters(t *testing.T) {
	rule := func(when string) *Rules {
		return mustLoad(t, "rules:\n  - id: a\n    type: header\n    name: X-Missing\n    count: 1\n    when: {hop: any, "+when+"}\n")
	}
	chain := evidence(
		hop("http://www.example.com/", 301),
		hop("https://www.example.com/gone", 404, "Content-Type: text/html; charset=utf-8"),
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
		{"host glob", "host: '*.example.com'", 2},
		{"host no match", "host: other.ch", 0},
		{"content type prefix", "content-type: text/html", 1},
		{"content type no match", "content-type: image/", 0},
		{"url", "url: '/gone$'", 1},
		{"url no match", "url: 'nowhere'", 0},
		{"not-url", "not-url: '/gone$'", 1},
		{"not-url matches all", "not-url: 'example'", 0},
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
	r := mustLoad(t, "rules:\n  - id: a\n    tags: [Req-01.1, Req-01.2, security]\n    type: header\n    name: X-Missing\n    count: 1\n")
	findings := r.EvaluateResponse(evidence(hop("https://a/", 200)), "page")
	require.Len(t, findings, 1)
	assert.Equal(t, []string{"Req-01.1", "Req-01.2", "security"}, findings[0].Tags)
}

const maxAgeRegex = `(?:^|[ ,])max-age=(\d+)`

func TestHeader_ValueMax(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: ttl\n    type: header\n    name: Cache-Control\n    value: {regex: '"+maxAgeRegex+"', max: 300}\n")
	eval := func(lines ...string) []vo.CheckFinding {
		return r.EvaluateResponse(evidence(hop("https://a/", 200, lines...)), "page")
	}

	assert.Empty(t, eval("Cache-Control: public, max-age=300"))

	above := eval("Cache-Control: max-age=301")
	require.Len(t, above, 1)
	assert.Contains(t, above[0].Message, "301 is above 300")

	cdnOnly := eval("Cache-Control: s-maxage=31536000")
	require.Len(t, cdnOnly, 1)
	assert.Contains(t, cdnOnly[0].Message, "does not match")

	twoLines := eval("Cache-Control: max-age=60", "Cache-Control: max-age=900")
	require.Len(t, twoLines, 1)
	assert.Contains(t, twoLines[0].Message, "900 is above 300")

	missing := eval()
	require.Len(t, missing, 1)
	assert.Contains(t, missing[0].Message, "header missing")
}

func TestHeader_ValueOptional(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: ttl\n    type: header\n    name: Cache-Control\n    value: {regex: '"+maxAgeRegex+"', max: 300, optional: true}\n")
	eval := func(lines ...string) []vo.CheckFinding {
		return r.EvaluateResponse(evidence(hop("https://a/", 200, lines...)), "page")
	}
	assert.Empty(t, eval())
	assert.Empty(t, eval("Cache-Control: public"))
	assert.Empty(t, eval("Cache-Control: no-store"))
	assert.Empty(t, eval("Cache-Control: s-maxage=999999"))

	above := eval("Cache-Control: max-age=301")
	require.Len(t, above, 1)
	assert.Contains(t, above[0].Message, "301 is above 300")
}

func TestHeader_ValueMinAndMax(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: ttl\n    type: header\n    name: Cache-Control\n    value: {regex: '"+maxAgeRegex+"', min: 86400, max: 604800}\n")
	eval := func(line string) []vo.CheckFinding {
		return r.EvaluateResponse(evidence(hop("https://a/", 200, line)), "page")
	}
	require.Len(t, eval("Cache-Control: max-age=3600"), 1)
	assert.Contains(t, eval("Cache-Control: max-age=3600")[0].Message, "3600 is below 86400")
	assert.Empty(t, eval("Cache-Control: max-age=86400"))
	assert.Empty(t, eval("Cache-Control: max-age=604800"))
	require.Len(t, eval("Cache-Control: max-age=604801"), 1)
	assert.Contains(t, eval("Cache-Control: max-age=604801")[0].Message, "604801 is above 604800")
}

func TestWhen_URLIsMatchedPerHop(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: ttl\n    type: header\n    name: Cache-Control\n    value: {regex: '"+maxAgeRegex+"', max: 3600, optional: true}\n    when: {hop: any, not-url: '\\.[0-9a-f]{10}\\.css'}\n")
	findings := r.EvaluateResponse(evidence(
		hop("https://a/old", 301, "Cache-Control: max-age=999999999"),
		hop("https://a/new.1a2b3c4d5e.css", 200, "Cache-Control: max-age=31536000"),
	), "page")
	require.Len(t, findings, 1)
	assert.Equal(t, "https://a/old", findings[0].URL)
}

func TestWhen_Header(t *testing.T) {
	rule := func(conds string) *Rules {
		return mustLoad(t, "rules:\n  - id: a\n    type: header\n    name: X-Need\n    count: 1\n    when: {header: "+conds+"}\n")
	}
	ran := func(r *Rules, lines ...string) (findings int, applied bool) {
		out := r.CheckResponse(evidence(hop("https://a/", 200, lines...)), "page")
		return len(out.Findings), len(out.Ran) > 0
	}

	notNoCache := rule("[{name: cache-control, not-regex: 'no-cache'}]")
	_, applied := ran(notNoCache, "Cache-Control: no-cache")
	assert.False(t, applied)
	n, applied := ran(notNoCache, "Cache-Control: max-age=60")
	assert.True(t, applied)
	assert.Equal(t, 1, n)
	_, applied = ran(notNoCache)
	assert.True(t, applied, "a missing header holds not-regex")
	_, applied = ran(notNoCache, "Cache-Control: public", "Cache-Control: no-cache")
	assert.False(t, applied, "any line with the text breaks not-regex")

	noETag := rule("[{name: ETag, absent: true}]")
	_, applied = ran(noETag, `ETag: "x"`)
	assert.False(t, applied)
	_, applied = ran(noETag)
	assert.True(t, applied)

	revalidate := rule("[{name: Cache-Control, regex: 'must-revalidate'}]")
	_, applied = ran(revalidate, "Cache-Control: max-age=60")
	assert.False(t, applied)
	_, applied = ran(revalidate, "Cache-Control: max-age=60, must-revalidate")
	assert.True(t, applied)

	both := rule("[{name: Cache-Control, regex: 'public'}, {name: ETag, absent: true}]")
	_, applied = ran(both, "Cache-Control: public", `ETag: "x"`)
	assert.False(t, applied)
	_, applied = ran(both, "Cache-Control: public")
	assert.True(t, applied)
}

func TestWhen_Own(t *testing.T) {
	r := mustLoad(t, "ownhosts: ['example.com', '*.example.com']\nrules:\n  - id: a\n    tags: [t1]\n    type: header\n    name: X-Missing\n    count: 1\n    when: {hop: any, own: true}\n")
	urls := func(r *Rules) []string {
		var out []string
		for _, u := range []string{"https://www.example.com/a", "https://EXAMPLE.COM:8443/b", "https://cdn.thirdparty.com/c", "https://example.com.evil.com/d"} {
			for _, f := range r.EvaluateResponse(evidence(hop(u, 200)), "page") {
				out = append(out, f.URL)
			}
		}
		return out
	}
	want := []string{"https://www.example.com/a", "https://EXAMPLE.COM:8443/b"}
	assert.Equal(t, want, urls(r))
	assert.Equal(t, want, urls(r.Narrow([]string{"t1"}, nil)), "own survives Narrow")
}

func TestHeader_ValueJoin(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: ttl\n    type: header\n    name: Cache-Control\n    value: {regex: '"+maxAgeRegex+"', max: 300, join: true}\n")
	eval := func(lines ...string) []vo.CheckFinding {
		return r.EvaluateResponse(evidence(hop("https://a/", 200, lines...)), "page")
	}
	assert.Empty(t, eval("Cache-Control: public", "Cache-Control: max-age=60, must-revalidate"))
	above := eval("Cache-Control: public", "Cache-Control: max-age=900")
	require.Len(t, above, 1)
	assert.Contains(t, above[0].Message, "900 is above 300")
	assert.Len(t, eval("Cache-Control: public"), 1, "joined lines still need a match")

	exact := mustLoad(t, "rules:\n  - id: a\n    type: header\n    name: Cache-Control\n    value: {regex: '^public, max-age=31536000$', join: true}\n")
	assert.Empty(t, exact.EvaluateResponse(evidence(hop("https://a/", 200, "Cache-Control: public", "Cache-Control: max-age=31536000")), "page"))
}

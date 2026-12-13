package ci

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const hostRules = `
ownhosts: [a.test, '*.a.test']
hosts: [explicit.example]
rules:
  - id: tls
    tags: [Req-03.1]
    type: tls
    accept: ["1.2"]
`

// refusingProber records the hosts it was asked for and cannot connect to any
func refusingProber(asked *[]string) sitecheck.HostProber {
	var mu sync.Mutex
	return sitecheck.HostProber{Dial: func(_ context.Context, _, addr string) (net.Conn, error) {
		mu.Lock()
		*asked = append(*asked, addr)
		mu.Unlock()
		return nil, assert.AnError
	}}
}

func TestCheckHostsProbesTheOwnHostsOnce(t *testing.T) {
	rules := loadChecks(t, hostRules)
	results := []PageResult{
		{URL: "https://www.a.test/", Hosts: []string{"www.a.test", "cdn.other.com"}},
		{URL: "https://www.a.test/x", Hosts: []string{"www.a.test", "a.test"}},
		{URL: "https://www.a.test/probe", Probe: true, Hosts: []string{"explicit.example"}},
	}
	var asked []string
	got := CheckHosts(context.Background(), rules, results, refusingProber(&asked))

	order := make([]string, 0, len(got))
	for _, h := range got {
		order = append(order, h.Host)
	}
	assert.Equal(t, []string{"explicit.example", "a.test", "www.a.test", "cdn.other.com"}, order,
		"the listed hosts first, then the own ones found on pages, then the others")
	assert.ElementsMatch(t, []string{"explicit.example:443", "a.test:443", "www.a.test:443"}, asked, "each once")

	assert.False(t, got[0].Skipped)
	require.Len(t, got[0].Checks, 1)
	assert.Equal(t, "tls", got[0].Checks[0].Rule)
	assert.Equal(t, "explicit.example", got[0].Checks[0].URL)
	assert.Contains(t, got[0].Checks[0].Message, "cannot connect to explicit.example:443")

	assert.Equal(t, []string{"tls"}, got[0].Ran)
	assert.Empty(t, got[3].Ran, "a skipped host ran nothing")

	other := got[3]
	assert.True(t, other.Skipped)
	assert.Contains(t, other.Reason, "ownhosts")
	assert.Empty(t, other.Checks)
}

func TestCheckHostsWithoutHostRules(t *testing.T) {
	rules := loadChecks(t, "hosts: [a.test]\nrules:\n  - id: s\n    type: status\n    expect: 200\n")
	var asked []string
	assert.Nil(t, CheckHosts(context.Background(), rules, []PageResult{{Hosts: []string{"a.test"}}}, refusingProber(&asked)))
	assert.Empty(t, asked)
	assert.Nil(t, CheckHosts(context.Background(), nil, nil, sitecheck.HostProber{}))
}

func TestValidatePagesCollectsTheHostsOfAPage(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		resp := &http.Response{Request: req, StatusCode: http.StatusOK, Header: http.Header{}, Proto: "HTTP/1.1"}
		resp.Header.Set("Content-Type", "text/html")
		resp.Body = io.NopCloser(strings.NewReader(`<html><body><img src="https://img.a.test/x.jpg"><script src="http://plain.a.test/x.js"></script></body></html>`))
		return resp, nil
	})}
	got := ValidatePages(t.Context(), nil, []string{"https://www.a.test/"}, ValidateOptions{Checks: loadChecks(t, hostRules), Client: client})
	require.Len(t, got, 1)
	assert.Equal(t, []string{"img.a.test", "www.a.test"}, got[0].Hosts)

	noHostRules := loadChecks(t, "rules:\n  - id: s\n    type: status\n    expect: 200\n")
	got = ValidatePages(t.Context(), nil, []string{"https://www.a.test/"}, ValidateOptions{Checks: noHostRules, Client: client})
	assert.Empty(t, got[0].Hosts)
}

func TestFromStatusCarriesTheHosts(t *testing.T) {
	st := vo.Status{Results: map[string]vo.ScrapeResult{
		"https://x/": {TargetURL: "https://x/", Code: 200, Group: "index", ContentType: "text/html", Hosts: []string{"x", "img.x"}},
	}}
	got := FromStatus(st, []string{"https://x/"})
	assert.Equal(t, []string{"x", "img.x"}, got[0].Hosts)
}

func hostFinding(level vo.ValidationLevel) vo.CheckFinding {
	return vo.CheckFinding{Rule: "tls", Tags: []string{"Req-03.1"}, Level: level, URL: "a.test", Message: "TLS 1.0 is accepted, want it refused"}
}

func TestRunWithHosts(t *testing.T) {
	clean := Run{Results: []PageResult{checked()}, Hosts: []HostResult{{Host: "a.test"}, {Host: "b.other", Skipped: true, Reason: "not in ownhosts"}}}
	s := clean.Summary()
	assert.Equal(t, 1, s.Hosts, "a skipped host is not probed")
	assert.Equal(t, 1, s.HostsSkipped)
	assert.Equal(t, 0, s.HostsFailed)
	assert.Equal(t, 0, clean.ExitCode())

	broken := Run{Results: []PageResult{checked()}, Hosts: []HostResult{{Host: "a.test", Checks: []vo.CheckFinding{hostFinding(vo.ValidationLevelError)}}}}
	assert.Equal(t, 1, broken.Summary().HostsFailed)
	assert.Equal(t, 3, broken.ExitCode())

	broken.Policy = Policy{FailOn: "none"}
	assert.Equal(t, 0, broken.ExitCode())

	warn := Run{Results: []PageResult{checked()}, Hosts: []HostResult{{Host: "a.test", Checks: []vo.CheckFinding{hostFinding(vo.ValidationLevelWarning)}}}}
	assert.Equal(t, 0, warn.ExitCode())
	warn.Policy = Policy{FailOn: "warn"}
	assert.Equal(t, 3, warn.ExitCode())
}

func hostsRun() Run {
	run := checksRun()
	run.Rules = append(run.Rules, sitecheck.RuleInfo{ID: "tls", Tags: []string{"Req-03.1"}, Type: "tls"})
	run.Hosts = []HostResult{
		{Host: "a.test", Checks: []vo.CheckFinding{hostFinding(vo.ValidationLevelError)}},
		{Host: "cdn.other.com", Skipped: true, Reason: "not in ownhosts"},
	}
	return run
}

func TestFormatTextListsHosts(t *testing.T) {
	out := render(t, FormatText, hostsRun())
	assert.Contains(t, out, "host a.test\n")
	assert.Contains(t, out, "  • ❌ tls [Req-03.1]: TLS 1.0 is accepted, want it refused (a.test)")
	assert.Contains(t, out, "host cdn.other.com\n  • ⏭️ not checked: not in ownhosts")
	assert.Contains(t, out, "Hosts:     1 failed, 1 skipped, 2 total\n")
}

func TestFormatTextWithoutHostsIsUnchanged(t *testing.T) {
	out := render(t, FormatText, checksRun())
	assert.NotContains(t, out, "host ")
	assert.NotContains(t, out, "Hosts:")
}

func TestFormatJSONHasHosts(t *testing.T) {
	var doc struct {
		Summary struct {
			Hosts, HostsFailed, HostsSkipped int
		} `json:"summary"`
		Hosts []struct {
			Host    string `json:"host"`
			Skipped bool   `json:"skipped"`
			Reason  string `json:"reason"`
			Failed  bool   `json:"failed"`
			Checks  []struct {
				Rule    string
				Tags    []string
				Message string
			}
		} `json:"hosts"`
	}
	require.NoError(t, json.Unmarshal([]byte(render(t, FormatJSON, hostsRun())), &doc))
	assert.Equal(t, 1, doc.Summary.Hosts)
	assert.Equal(t, 1, doc.Summary.HostsFailed)
	assert.Equal(t, 1, doc.Summary.HostsSkipped)
	require.Len(t, doc.Hosts, 2)
	assert.True(t, doc.Hosts[0].Failed)
	assert.Equal(t, []string{"Req-03.1"}, doc.Hosts[0].Checks[0].Tags)
	assert.True(t, doc.Hosts[1].Skipped)
	assert.Equal(t, "not in ownhosts", doc.Hosts[1].Reason)
}

func TestFormatJSONWithoutHostsHasNoHostKeys(t *testing.T) {
	out := render(t, FormatJSON, checksRun())
	for _, key := range []string{`"hosts"`, `"hostsFailed"`, `"hostsSkipped"`} {
		assert.NotContains(t, out, key)
	}
}

func TestFormatJUnitCountsHostFindingsPerRule(t *testing.T) {
	out := render(t, FormatJUnit, hostsRun())
	assert.Contains(t, out, `name="tls [Req-03.1]"`)
	assert.Contains(t, out, "1 findings on 1 hosts")
	assert.Contains(t, out, "a.test: TLS 1.0 is accepted, want it refused")
	assert.Contains(t, out, "2 findings on 2 pages", "the page rules say pages as before")
}

func TestFormatGitHubAnnotatesHostFindings(t *testing.T) {
	out := render(t, FormatGitHub, hostsRun())
	assert.Contains(t, out, "::error title=tls [Req-03.1]::a.test: TLS 1.0 is accepted, want it refused")
}

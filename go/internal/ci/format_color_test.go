package ci

import (
	"testing"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
)

func passFailRun() Run {
	return Run{
		Rules: []sitecheck.RuleInfo{{ID: "hsts", Tags: []string{"Req-01.1"}, Type: "header"}, {ID: "mixed", Type: "subresource-scheme"}, {ID: "tls", Tags: []string{"Req-03.1"}, Type: "tls"}},
		Results: []PageResult{
			{URL: "https://x/", Status: 200, State: StateChecked, Ran: []string{"hsts", "mixed"}, Checks: []vo.CheckFinding{
				{Rule: "mixed", Level: vo.ValidationLevelWarning, URL: "https://x/", Message: "img src=http://i/a.jpg uses http"},
			}},
			{URL: "https://x/other", Status: 200, State: StateChecked, Ran: []string{"hsts"}, Checks: []vo.CheckFinding{
				{Rule: "hsts", Tags: []string{"Req-01.1"}, Level: vo.ValidationLevelError, URL: "https://x/other", Message: "0 header lines, want 1"},
			}},
		},
		Hosts: []HostResult{
			{Host: "a.test", Ran: []string{"tls"}},
			{Host: "b.test", Ran: []string{"tls"}, Checks: []vo.CheckFinding{{Rule: "tls", Tags: []string{"Req-03.1"}, Level: vo.ValidationLevelError, URL: "b.test", Message: "TLS 1.0 is accepted, want it refused"}}},
			{Host: "cdn.other", Skipped: true, Reason: "not in ownhosts"},
		},
	}
}

func TestFormatTextShowsThePassedRulesInRuleOrder(t *testing.T) {
	out := render(t, FormatText, passFailRun())
	page := "https://x/\n  • ✅ hsts [Req-01.1]\n  • ⚠️ mixed: img src=http://i/a.jpg uses http (https://x/)\n"
	assert.Contains(t, out, page, "a passed rule and a finding, in the order of the rules")
	assert.Contains(t, out, "https://x/other\n  • ❌ hsts [Req-01.1]: 0 header lines, want 1 (https://x/other)\n  • ❌ failed: 1 check errors\n")
	assert.NotContains(t, out, "✅ mixed", "a rule with a finding did not pass")

	assert.Contains(t, out, "host a.test\n  • ✅ tls [Req-03.1]\n\n")
	assert.Contains(t, out, "host b.test\n  • ❌ tls [Req-03.1]: TLS 1.0 is accepted, want it refused (b.test)\n  • ❌ failed: 1 check errors\n")
	assert.Contains(t, out, "host cdn.other\n  • ⏭️ not checked: not in ownhosts\n")
}

func TestFormatTextShowsNoPassesWithoutRan(t *testing.T) {
	out := render(t, FormatText, checksRun())
	assert.NotContains(t, out, "✅")
}

func TestFormatTextHasNoEscapeCodesUnlessAskedFor(t *testing.T) {
	assert.NotContains(t, render(t, FormatText, passFailRun()), "\x1b[")
}

func TestFormatTextInColor(t *testing.T) {
	run := passFailRun()
	run.Color = true
	out := render(t, FormatText, run)

	assert.Contains(t, out, "\x1b[1mhttps://x/\x1b[0m\n", "the url is bold")
	assert.Contains(t, out, "\x1b[32m  • ✅ hsts [Req-01.1]\x1b[0m\n", "a pass is green")
	assert.Contains(t, out, "\x1b[33m  • ⚠️ mixed: img src=http://i/a.jpg uses http (https://x/)\x1b[0m\n", "a warning is yellow")
	assert.Contains(t, out, "\x1b[31m  • ❌ hsts [Req-01.1]: 0 header lines, want 1 (https://x/other)\x1b[0m\n", "a failure is red")
	assert.Contains(t, out, "\x1b[31m  • ❌ failed: 1 check errors\x1b[0m\n")
	assert.Contains(t, out, "\x1b[1mhost a.test\x1b[0m\n\x1b[32m  • ✅ tls [Req-03.1]\x1b[0m\n")
	assert.Contains(t, out, "\x1b[2m  • ⏭️ not checked: not in ownhosts\x1b[0m\n", "what was not looked at is dim")
	assert.Contains(t, out, "Pages:     \x1b[1;31m1 failed\x1b[0m, \x1b[1;32m1 passed\x1b[0m, 2 total\n", "the summary counts are colored")
}

func TestFormatTextColorsErrorsAndSkippedPages(t *testing.T) {
	run := Run{Color: true, Results: []PageResult{
		{URL: "https://x/down", State: StateError, Reason: "connection refused"},
		{URL: "https://x/gone", State: StateSkipped, Reason: "HTTP 404"},
	}}
	out := render(t, FormatText, run)
	assert.Contains(t, out, "\x1b[31m  • ❌ error: connection refused\x1b[0m\n")
	assert.Contains(t, out, "\x1b[2m  • ⏭️ skipped: HTTP 404\x1b[0m\n")
}

package ci

import (
	"strings"
	"testing"
	"time"

	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
)

func lines(ls ...string) string { return strings.Join(ls, "\n") + "\n" }

// body is the report without the summary
func body(out string) string {
	before, _, ok := strings.Cut(out, "Pages:")
	if !ok {
		return out
	}
	return strings.ReplaceAll(before, "no page was validated\n\n", "")
}

func summaryOf(out string) string {
	i := strings.Index(out, "Pages:")
	if i < 0 {
		return ""
	}
	return out[i:]
}

func textCheck(rule string, level vo.ValidationLevel, url, source, msg string, tags ...string) vo.CheckFinding {
	return vo.CheckFinding{Rule: rule, Tags: tags, Level: level, URL: url, Source: source, Message: msg}
}

func textShape(sev semanticshape.Severity, rule, msg, source string, tags ...string) *semanticshape.Finding {
	return &semanticshape.Finding{Severity: sev, Rule: rule, Message: msg, Source: source, Tags: tags}
}

func textShapePage(url string, score *semanticshape.ScoreNode, findings ...*semanticshape.Finding) PageResult {
	return PageResult{URL: url, State: StateValidated, Report: &semanticshape.Report{Group: "g", Shape: "s", Score: score, Findings: findings}}
}

func repeatFinding(n int, f *semanticshape.Finding) []*semanticshape.Finding {
	out := make([]*semanticshape.Finding, n)
	for i := range out {
		c := *f
		out[i] = &c
	}
	return out
}

func targetRun() Run {
	const base = "https://shop.example/p/1"
	tooShort := textShape(semanticshape.SeverityError, "attr:min-length", "got 0, expected at least 10", "default.semanticshape.html:5", "req-10", "Req-62.2")
	return Run{
		Policy: Policy{FailOn: "error"},
		Rules: []sitecheck.RuleInfo{
			{ID: "hashed-assets-public", Tags: []string{"req-4", "Req-04.1"}},
			{ID: "html-revalidates", Tags: []string{"req-4", "Req-04.7"}},
			{ID: "image-status", Tags: []string{"Req-64.7"}},
			{ID: "tls-versions", Tags: []string{"req-3", "Req-03.1"}},
			{ID: "certificate", Tags: []string{"req-3", "Req-03.3"}},
		},
		Duration: 5900 * time.Millisecond,
		Results: []PageResult{
			{
				URL: base, State: StateValidated,
				Report: &semanticshape.Report{Score: &semanticshape.ScoreNode{Points: 8, Max: 10}, Findings: repeatFinding(7, tooShort)},
				Ran:    []string{"hashed-assets-public", "html-revalidates", "image-status"},
				Checks: []vo.CheckFinding{
					textCheck("html-revalidates", vo.ValidationLevelError, base, "", `Cache-Control: "private, no-store" does not match …`, "req-4", "Req-04.7"),
					textCheck("image-status", vo.ValidationLevelWarning, "https://shop.example/image/a", base, "status 404", "Req-64.7"),
				},
			},
			{URL: "https://shop.example/old", State: StateSkipped, Reason: "not html"},
		},
		Hosts: []HostResult{{
			Host: "shop.example", Ran: []string{"tls-versions", "certificate"},
			Checks: []vo.CheckFinding{textCheck("certificate", vo.ValidationLevelError, "shop.example", "", "expired", "req-3", "Req-03.3")},
		}},
	}
}

// The sections of the target report of the spec. Its failed line says "2 error
// findings" and its summary counts 1 error, which no run with these findings
// can produce, so the line and the summary here are the ones the run gives.
func TestFormatTextReproducesTheTargetSections(t *testing.T) {
	out := render(t, FormatText, targetRun())
	assert.Equal(t, lines(
		"https://shop.example/p/1",
		"  • score 80% (8/10)",
		"  • ✅ hashed-assets-public [req-4, Req-04.1]",
		`  • ❌ html-revalidates [req-4, Req-04.7]: Cache-Control: "private, no-store" does not match … (https://shop.example/p/1)`,
		"  • ⚠️ image-status [Req-64.7]: status 404 (https://shop.example/image/a, on https://shop.example/p/1)",
		"  • ❌ attr:min-length [req-10, Req-62.2]: got 0, expected at least 10 (default.semanticshape.html:5) (×7)",
		"  • ❌ failed: 7 error findings, 1 check errors",
		"",
		"https://shop.example/old",
		"  • ⏭️ skipped: not html",
		"",
		"host shop.example",
		"  • ✅ tls-versions [req-3, Req-03.1]",
		"  • ❌ certificate [req-3, Req-03.3]: expired (shop.example)",
		"  • ❌ failed: 1 check errors",
		"",
	), body(out))
	assert.Equal(t, lines(
		"Pages:     1 failed, 1 skipped, 2 total",
		"Hosts:     1 failed, 1 total",
		"Checks:    3 failed, 2 passed, 5 total",
		"Findings:  9 errors, 1 warning, 10 total",
		"Time:      5.9s",
	), summaryOf(out))
}

func TestFormatTextLines(t *testing.T) {
	const url = "https://x/p"
	score := &semanticshape.ScoreNode{Points: 8, Max: 10}
	tests := []struct {
		name string
		run  Run
		want string
	}{
		{"a passed check has its tags in brackets", Run{
			Rules:   []sitecheck.RuleInfo{{ID: "hsts", Tags: []string{"req-1", "Req-1"}}},
			Results: []PageResult{{URL: url, State: StateChecked, Ran: []string{"hsts"}}},
		}, lines(url, "  • ✅ hsts [req-1, Req-1]", "")},
		{"a passed check without tags has no brackets", Run{
			Rules:   []sitecheck.RuleInfo{{ID: "hsts"}},
			Results: []PageResult{{URL: url, State: StateChecked, Ran: []string{"hsts"}}},
		}, lines(url, "  • ✅ hsts", "")},
		{"a check finding without a source is located by its url", Run{
			Results: []PageResult{{URL: url, State: StateChecked, Checks: []vo.CheckFinding{
				textCheck("hsts", vo.ValidationLevelError, url, "", "missing"),
			}}},
		}, lines(url, "  • ❌ hsts: missing (https://x/p)", "  • ❌ failed: 1 check errors", "")},
		{"a check finding with a source names the page that referenced it", Run{
			Results: []PageResult{{URL: url, State: StateChecked, Checks: []vo.CheckFinding{
				textCheck("image-status", vo.ValidationLevelWarning, "https://x/i.png", url, "status 404", "Req-64.7"),
			}}},
		}, lines(url, "  • ⚠️ image-status [Req-64.7]: status 404 (https://x/i.png, on https://x/p)", "")},
		{"an info finding", Run{
			Results: []PageResult{{URL: url, State: StateChecked, Checks: []vo.CheckFinding{
				textCheck("note", vo.ValidationLevelInfo, url, "", "fyi"),
			}}},
		}, lines(url, "  • ℹ️ note: fyi (https://x/p)", "")},
		{"shape findings of every severity are located by their source", Run{
			Results: []PageResult{textShapePage(url, nil,
				textShape(semanticshape.SeverityError, "occurrence", "got 1, expected 0", "default.semanticshape.html:3"),
				textShape(semanticshape.SeverityWarn, "min-length", "short", "default.semanticshape.html:4", "req-2"),
				textShape(semanticshape.SeverityInfo, "attr:url", "odd", "default.semanticshape.html:5"),
			)},
		}, lines(url,
			"  • ❌ occurrence: got 1, expected 0 (default.semanticshape.html:3)",
			"  • ⚠️ min-length [req-2]: short (default.semanticshape.html:4)",
			"  • ℹ️ attr:url: odd (default.semanticshape.html:5)",
			"  • ❌ failed: 1 error findings", "")},
		{"the score is shown when the maximum is above zero", Run{
			Results: []PageResult{textShapePage(url, score)},
		}, lines(url, "  • score 80% (8/10)", "")},
		{"the score has one decimal when it needs it", Run{
			Results: []PageResult{textShapePage(url, &semanticshape.ScoreNode{Points: 5, Max: 6})},
		}, lines(url, "  • score 83.3% (5/6)", "")},
		{"the score is hidden when the maximum is zero", Run{
			Results: []PageResult{textShapePage(url, &semanticshape.ScoreNode{})},
		}, lines(url, "")},
		{"the score is hidden without a score", Run{
			Results: []PageResult{textShapePage(url, nil)},
		}, lines(url, "")},
		{"identical findings are one line with a count", Run{
			Results: []PageResult{textShapePage(url, nil, repeatFinding(3, textShape(semanticshape.SeverityWarn, "min-length", "short", "a.semanticshape.html:1"))...)},
		}, lines(url, "  • ⚠️ min-length: short (a.semanticshape.html:1) (×3)", "")},
		{"findings that differ in message or source stay apart, the first decides the position", Run{
			Results: []PageResult{textShapePage(url, nil,
				textShape(semanticshape.SeverityWarn, "min-length", "short", "a.semanticshape.html:1"),
				textShape(semanticshape.SeverityWarn, "min-length", "shorter", "a.semanticshape.html:1"),
				textShape(semanticshape.SeverityWarn, "min-length", "short", "a.semanticshape.html:2"),
				textShape(semanticshape.SeverityWarn, "min-length", "short", "a.semanticshape.html:1"),
			)},
		}, lines(url,
			"  • ⚠️ min-length: short (a.semanticshape.html:1) (×2)",
			"  • ⚠️ min-length: shorter (a.semanticshape.html:1)",
			"  • ⚠️ min-length: short (a.semanticshape.html:2)", "")},
		{"check findings that differ in url are not grouped", Run{
			Results: []PageResult{{URL: url, State: StateChecked, Checks: []vo.CheckFinding{
				textCheck("image-status", vo.ValidationLevelWarning, "https://x/a.png", url, "status 404"),
				textCheck("image-status", vo.ValidationLevelWarning, "https://x/b.png", url, "status 404"),
				textCheck("image-status", vo.ValidationLevelWarning, "https://x/a.png", url, "status 404"),
			}}},
		}, lines(url,
			"  • ⚠️ image-status: status 404 (https://x/a.png, on https://x/p) (×2)",
			"  • ⚠️ image-status: status 404 (https://x/b.png, on https://x/p)", "")},
		{"a skipped page", Run{
			Results: []PageResult{{URL: url, State: StateSkipped, Reason: "not html"}},
		}, lines(url, "  • ⏭️ skipped: not html", "")},
		{"a page that could not be checked", Run{
			Results: []PageResult{{URL: url, State: StateError, Reason: "connection refused"}},
		}, lines(url, "  • ❌ error: connection refused", "")},
		{"a host that was not checked", Run{
			Hosts: []HostResult{{Host: "cdn.other", Skipped: true, Reason: "not in ownhosts"}},
		}, lines("host cdn.other", "  • ⏭️ not checked: not in ownhosts", "")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.run.Policy = Policy{FailOn: "error"}
			assert.Equal(t, tt.want, body(render(t, FormatText, tt.run)))
		})
	}
}

func TestFormatTextSummaryRows(t *testing.T) {
	page := func(state State) PageResult { return PageResult{URL: "https://x/" + string(state), State: state} }
	tests := []struct {
		name string
		run  Run
		want string
	}{
		{"pages are always there", Run{}, lines("Pages:     0 total")},
		{"a part of zero is left out, passed is what neither failed nor was skipped", Run{
			Results: []PageResult{page(StateValidated), page(StateChecked), page(StateSkipped)},
		}, lines("Pages:     1 skipped, 2 passed, 3 total")},
		{"a page that could not be checked is failed", Run{
			Results: []PageResult{page(StateError), page(StateValidated)},
		}, lines("Pages:     1 failed, 1 passed, 2 total")},
		{"a page that breaks the policy is failed", Run{
			Policy:  Policy{FailOn: "error"},
			Results: []PageResult{textShapePage("https://x/a", nil, textShape(semanticshape.SeverityError, "r", "m", "s:1"))},
		}, lines("Pages:     1 failed, 1 total", "Findings:  1 error, 1 total")},
		{"hosts appear with host results, a skipped host is counted", Run{
			Hosts: []HostResult{{Host: "a"}, {Host: "b", Skipped: true, Reason: "r"}},
		}, lines("Pages:     0 total", "Hosts:     1 skipped, 1 passed, 2 total")},
		{"checks count the rules that ran: a rule with findings once as failed", Run{
			Policy: Policy{FailOn: "error"},
			Results: []PageResult{
				{URL: "https://x/a", State: StateChecked, Ran: []string{"r1", "r2"}, Checks: []vo.CheckFinding{
					textCheck("r1", vo.ValidationLevelError, "https://x/a", "", "m1"),
					textCheck("r1", vo.ValidationLevelError, "https://x/a", "", "m2"),
				}},
				{URL: "https://x/b", State: StateChecked, Ran: []string{"r1"}},
			},
			Hosts: []HostResult{{Host: "h", Ran: []string{"t"}}},
		}, lines(
			"Pages:     1 failed, 1 passed, 2 total",
			"Hosts:     1 passed, 1 total",
			"Checks:    1 failed, 3 passed, 4 total",
			"Findings:  2 errors, 2 total")},
		{"findings list only the levels that occur, in the order of severity", Run{
			Results: []PageResult{{URL: "https://x/a", State: StateChecked, Checks: []vo.CheckFinding{
				textCheck("a", vo.ValidationLevelInfo, "https://x/a", "", "m"),
				textCheck("b", vo.ValidationLevelWarning, "https://x/a", "", "m"),
				textCheck("c", vo.ValidationLevelWarning, "https://x/a", "", "m"),
			}}},
		}, lines("Pages:     1 passed, 1 total", "Checks:    3 failed, 3 total", "Findings:  2 warnings, 1 info, 3 total")},
		{"findings count every finding, not the groups", Run{
			Results: []PageResult{textShapePage("https://x/a", nil, repeatFinding(7, textShape(semanticshape.SeverityWarn, "r", "m", "s:1"))...)},
		}, lines("Pages:     1 passed, 1 total", "Findings:  7 warnings, 7 total")},
		{"the time is in milliseconds below one second", Run{Duration: 42 * time.Millisecond}, lines("Pages:     0 total", "Time:      42ms")},
		{"the time is in seconds from one second up", Run{Duration: time.Second}, lines("Pages:     0 total", "Time:      1.0s")},
		{"the time is rounded to a tenth", Run{Duration: 12345 * time.Millisecond}, lines("Pages:     0 total", "Time:      12.3s")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, summaryOf(render(t, FormatText, tt.run)))
		})
	}
}

func TestFormatTextHasNoOldSummary(t *testing.T) {
	out := render(t, FormatText, timedRun())
	assert.NotContains(t, out, "done in")
	assert.NotContains(t, out, "pages 3, validated")
}

func TestFormatTextWithoutColorKeepsBulletsAndIcons(t *testing.T) {
	out := render(t, FormatText, targetRun())
	assert.NotContains(t, out, "\x1b[")
	assert.Contains(t, out, "  • ✅ ")
	assert.Contains(t, out, "  • ❌ ")
}

func TestFormatTextColors(t *testing.T) {
	run := targetRun()
	run.Color = true
	run.Results = append(run.Results, PageResult{URL: "https://shop.example/n", State: StateChecked, Checks: []vo.CheckFinding{
		textCheck("note", vo.ValidationLevelInfo, "https://shop.example/n", "", "fyi"),
	}})
	out := render(t, FormatText, run)
	for want, why := range map[string]string{
		"\x1b[1mhttps://shop.example/p/1\x1b[0m\n":                                                                                "a heading is bold",
		"\x1b[1mhost shop.example\x1b[0m\n":                                                                                       "a host heading is bold",
		"\x1b[32m  • ✅ hashed-assets-public [req-4, Req-04.1]\x1b[0m\n":                                                           "a passed check is green, bullet included",
		"\x1b[31m  • ❌ certificate [req-3, Req-03.3]: expired (shop.example)\x1b[0m\n":                                            "an error is red",
		"\x1b[33m  • ⚠️ image-status [Req-64.7]: status 404 (https://shop.example/image/a, on https://shop.example/p/1)\x1b[0m\n": "a warning is yellow",
		"\x1b[2m  • ℹ️ note: fyi (https://shop.example/n)\x1b[0m\n":                                                               "info is dim",
		"\x1b[2m  • ⏭️ skipped: not html\x1b[0m\n":                                                                                "skipped is dim",
		"\x1b[31m  • ❌ failed: 1 check errors\x1b[0m\n":                                                                           "a failed line is red",
		"Pages:     \x1b[1;31m1 failed\x1b[0m, \x1b[1;33m1 skipped\x1b[0m, \x1b[1;32m1 passed\x1b[0m, 3 total\n":                  "failed bold red, skipped bold yellow, passed bold green, total plain",
		"Hosts:     \x1b[1;31m1 failed\x1b[0m, 1 total\n":                                                                         "",
		"Checks:    \x1b[1;31m4 failed\x1b[0m, \x1b[1;32m2 passed\x1b[0m, 6 total\n":                                              "passed bold green",
	} {
		assert.Contains(t, out, want, why)
	}
	assert.Contains(t, out, "Findings:  9 errors, 1 warning, 1 info, 11 total\n", "the finding levels are plain")
	assert.Contains(t, out, "Time:      5.9s\n")
}

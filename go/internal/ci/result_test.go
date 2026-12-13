package ci

import (
	"testing"

	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/stretchr/testify/assert"
)

func report(points, maximum int, severities ...semanticshape.Severity) *semanticshape.Report {
	r := &semanticshape.Report{Score: &semanticshape.ScoreNode{Points: points, Max: maximum}}
	for _, s := range severities {
		r.Findings = append(r.Findings, &semanticshape.Finding{Severity: s, Rule: "occurrence", Message: "m"})
	}
	return r
}

func validated(r *semanticshape.Report) PageResult {
	return PageResult{URL: "https://x/", State: StateValidated, Report: r}
}

func TestPolicyBreaks(t *testing.T) {
	const (
		e = semanticshape.SeverityError
		w = semanticshape.SeverityWarn
		i = semanticshape.SeverityInfo
	)
	tests := []struct {
		name   string
		policy Policy
		page   PageResult
		want   []string
	}{
		{"error finding breaks error policy", Policy{FailOn: "error"}, validated(report(10, 10, e)), []string{"1 error findings"}},
		{"two error findings", Policy{FailOn: "error"}, validated(report(10, 10, e, e)), []string{"2 error findings"}},
		{"warn does not break error policy", Policy{FailOn: "error"}, validated(report(10, 10, w, i)), nil},
		{"warn breaks warn policy", Policy{FailOn: "warn"}, validated(report(10, 10, w)), []string{"1 warn findings"}},
		{"error breaks warn policy", Policy{FailOn: "warn"}, validated(report(10, 10, e)), []string{"1 error findings"}},
		{"none never breaks on findings", Policy{FailOn: "none"}, validated(report(10, 10, e, w)), nil},
		{"empty policy defaults to error", Policy{}, validated(report(10, 10, e)), []string{"1 error findings"}},
		{"score below the minimum", Policy{FailOn: "none", MinScore: 80}, validated(report(799, 1000)), []string{"score 79.9% is below 80%"}},
		{"score at the minimum", Policy{FailOn: "none", MinScore: 80}, validated(report(800, 1000)), nil},
		{"max 0 is exempt from the minimum", Policy{FailOn: "none", MinScore: 80}, validated(report(0, 0)), nil},
		{"skipped page", Policy{FailOn: "error", MinScore: 100}, PageResult{State: StateSkipped, Reason: "HTTP 404"}, nil},
		{"error page", Policy{FailOn: "error", MinScore: 100}, PageResult{State: StateError, Reason: "boom"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ReasonTexts(tt.policy.Breaks(tt.page))
			if tt.want == nil {
				assert.Empty(t, got)
				return
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestPolicyBreaksReportsBothReasons(t *testing.T) {
	got := ReasonTexts(Policy{FailOn: "error", MinScore: 90}.Breaks(validated(report(50, 100, semanticshape.SeverityError))))
	assert.Equal(t, []string{"1 error findings", "score 50.0% is below 90%"}, got)
}

func TestExitCode(t *testing.T) {
	clean := validated(report(10, 10))
	failed := validated(report(10, 10, semanticshape.SeverityError))
	errored := PageResult{State: StateError, Reason: "boom"}
	skipped := PageResult{State: StateSkipped, Reason: "HTTP 404"}
	policy := Policy{FailOn: "error"}

	tests := []struct {
		name string
		run  Run
		want int
	}{
		{"clean", Run{Results: []PageResult{clean}, Policy: policy}, 0},
		{"error page", Run{Results: []PageResult{clean, errored}, Policy: policy}, 2},
		{"failed page only", Run{Results: []PageResult{clean, failed}, Policy: policy}, 3},
		{"error beats failed", Run{Results: []PageResult{failed, errored}, Policy: policy}, 2},
		{"truncated", Run{Results: []PageResult{clean}, Policy: policy, Truncated: true}, 2},
		{"zero validated pages", Run{Results: []PageResult{skipped}, Policy: policy}, 2},
		{"no pages at all", Run{Policy: policy}, 2},
		{"skipped plus clean", Run{Results: []PageResult{skipped, clean}, Policy: policy}, 0},
		{"fail-on none", Run{Results: []PageResult{failed}, Policy: Policy{FailOn: "none"}}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.run.ExitCode())
		})
	}
}

func TestSummary(t *testing.T) {
	run := Run{
		Policy: Policy{FailOn: "error"},
		Results: []PageResult{
			validated(report(10, 10)),
			validated(report(10, 10, semanticshape.SeverityError)),
			{State: StateSkipped},
			{State: StateError},
		},
	}
	assert.Equal(t, Summary{Pages: 4, Validated: 2, Skipped: 1, Errors: 1, Failed: 1, PagesFailed: 2, PagesSkipped: 1, PagesPassed: 1, FindingErrors: 1}, run.Summary())
}

func TestRunProblems(t *testing.T) {
	clean := validated(report(10, 10))
	skipped := PageResult{State: StateSkipped, Reason: "HTTP 404"}
	assert.Empty(t, Run{Results: []PageResult{clean, skipped}}.Problems())
	assert.Equal(t, []string{"crawl truncated: max pages reached"}, Run{Results: []PageResult{clean}, Truncated: true}.Problems())
	assert.Equal(t, []string{"no page was validated"}, Run{Results: []PageResult{skipped}}.Problems())
	assert.Equal(t, []string{"crawl truncated: max pages reached", "no page was validated"}, Run{Results: []PageResult{skipped}, Truncated: true}.Problems())
}

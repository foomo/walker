package ci

import (
	"testing"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
)

func checkFinding(level vo.ValidationLevel) vo.CheckFinding {
	return vo.CheckFinding{Rule: "hsts", Tags: []string{"Req-01.1"}, Level: level, URL: "https://x/", Message: "m"}
}

func checked(findings ...vo.CheckFinding) PageResult {
	return PageResult{URL: "https://x/", State: StateChecked, Checks: findings}
}

func TestPolicyBreaksOnCheckFindings(t *testing.T) {
	const (
		e = vo.ValidationLevelError
		w = vo.ValidationLevelWarning
		i = vo.ValidationLevelInfo
	)
	tests := []struct {
		name   string
		policy Policy
		page   PageResult
		want   []string
	}{
		{"error breaks", Policy{FailOn: "error"}, checked(checkFinding(e)), []string{"1 check errors"}},
		{"warning does not break error policy", Policy{FailOn: "error"}, checked(checkFinding(w), checkFinding(i)), nil},
		{"warning breaks warn policy", Policy{FailOn: "warn"}, checked(checkFinding(w)), []string{"1 check warnings"}},
		{"both counted", Policy{FailOn: "warn"}, checked(checkFinding(e), checkFinding(e), checkFinding(w)), []string{"2 check errors", "1 check warnings"}},
		{"none never breaks", Policy{FailOn: "none"}, checked(checkFinding(e)), nil},
		{"empty policy defaults to error", Policy{}, checked(checkFinding(e)), []string{"1 check errors"}},
		{"min score is for shapes only", Policy{FailOn: "none", MinScore: 100}, checked(checkFinding(e)), nil},
		{"skipped page with a check error", Policy{}, PageResult{State: StateSkipped, Checks: []vo.CheckFinding{checkFinding(e)}}, []string{"1 check errors"}},
		{"error page does not break", Policy{}, PageResult{State: StateError, Checks: []vo.CheckFinding{checkFinding(e)}}, nil},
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

func TestPolicyBreaksShapeAndCheckReasonsTogether(t *testing.T) {
	page := validated(report(10, 10, "error"))
	page.Checks = []vo.CheckFinding{checkFinding(vo.ValidationLevelError)}
	assert.Equal(t, []string{"1 error findings", "1 check errors"}, ReasonTexts(Policy{}.Breaks(page)))
}

func TestRunWithCheckedPages(t *testing.T) {
	clean := Run{Results: []PageResult{checked()}}
	assert.Equal(t, Summary{Pages: 1, Checked: 1, PagesPassed: 1}, clean.Summary())
	assert.Equal(t, 0, clean.ExitCode(), "a run that only checks is not 'nothing validated'")
	assert.Empty(t, clean.Problems())

	broken := Run{Results: []PageResult{checked(checkFinding(vo.ValidationLevelError)), checked()}}
	assert.Equal(t, Summary{Pages: 2, Checked: 2, Failed: 1, PagesFailed: 1, PagesPassed: 1, ChecksFailed: 1, FindingErrors: 1}, broken.Summary())
	assert.Equal(t, 3, broken.ExitCode())

	nothing := Run{Results: []PageResult{{State: StateSkipped}}}
	assert.Equal(t, 2, nothing.ExitCode())
	assert.Equal(t, []string{"no page was validated"}, nothing.Problems())
}

func TestSummaryCountsFailedSkippedPages(t *testing.T) {
	run := Run{Results: []PageResult{
		validated(report(10, 10)),
		{State: StateSkipped, Checks: []vo.CheckFinding{checkFinding(vo.ValidationLevelError)}},
	}}
	s := run.Summary()
	assert.Equal(t, 1, s.Skipped)
	assert.Equal(t, 1, s.Failed)
	assert.Equal(t, 3, run.ExitCode())
}

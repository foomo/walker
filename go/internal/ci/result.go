package ci

import (
	"fmt"
	"time"

	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
)

type State string

const (
	StateValidated State = "validated"
	// StateChecked is a page or probe that only the site checks looked at
	StateChecked State = "checked"
	StateSkipped State = "skipped"
	StateError   State = "error"
)

type PageResult struct {
	URL    string
	Status int
	Group  string
	State  State
	Reason string
	Report *semanticshape.Report
	// Probe is a url that was fetched for the checks only, not a page of the site
	Probe  bool
	Checks []vo.CheckFinding
	// Ran are the ids of the checks that had something to check on this page,
	// the ones without a finding passed
	Ran []string
	// Hosts are the https hosts the page touched, for CheckHosts
	Hosts []string
	// Subresources are what the page references for the subresource rules,
	// they are fetched once all pages are done and the findings added to Checks
	// of the page that referenced them
	Subresources []vo.SubresourceRef
	// CrossPage are the values the page contributes to the cross-page rules
	CrossPage []vo.CrossPageValue
}

// HostResult is what CheckHosts found out about a host.
type HostResult struct {
	Host string
	// Skipped is a host found on a page that is not in the ownhosts of the checks
	Skipped bool
	Reason  string
	Checks  []vo.CheckFinding
	// Ran are the ids of the host checks that were evaluated
	Ran []string
}

// Policy decides when a validated page fails. FailOn is "error", "warn" or
// "none"; empty means "error". MinScore is a percentage, 0 turns it off.
type Policy struct {
	FailOn   string
	MinScore float64
}

// Breaks returns why the page fails the policy, nothing for a page that
// passes or was not validated.
func (p Policy) Breaks(r PageResult) (reasons []string) {
	if r.State == StateError {
		return nil
	}
	if r.State == StateValidated && r.Report != nil {
		reasons = p.shapeReasons(r.Report)
	}
	return append(reasons, p.checkReasons(r.Checks)...)
}

// BreaksHost returns why the host fails the policy.
func (p Policy) BreaksHost(h HostResult) []string {
	return p.checkReasons(h.Checks)
}

func (p Policy) shapeReasons(report *semanticshape.Report) (reasons []string) {
	errors := report.Count(semanticshape.SeverityError)
	warnings := report.Count(semanticshape.SeverityWarn)
	switch p.FailOn {
	case "none":
	case "warn":
		if errors > 0 {
			reasons = append(reasons, fmt.Sprintf("%d error findings", errors))
		}
		if warnings > 0 {
			reasons = append(reasons, fmt.Sprintf("%d warn findings", warnings))
		}
	default:
		if errors > 0 {
			reasons = append(reasons, fmt.Sprintf("%d error findings", errors))
		}
	}
	if p.MinScore > 0 && report.Score != nil && report.Score.Max > 0 && report.Percent() < p.MinScore {
		reasons = append(reasons, fmt.Sprintf("score %.1f%% is below %g%%", report.Percent(), p.MinScore))
	}
	return reasons
}

// counts reports whether a check finding of the level breaks the policy
func (p Policy) counts(level vo.ValidationLevel) bool {
	switch {
	case p.FailOn == "none":
		return false
	case level == vo.ValidationLevelError:
		return true
	}
	return p.FailOn == "warn" && level == vo.ValidationLevelWarning
}

func (p Policy) checkReasons(findings []vo.CheckFinding) (reasons []string) {
	var errors, warnings int
	for _, f := range findings {
		switch f.Level {
		case vo.ValidationLevelError:
			errors++
		case vo.ValidationLevelWarning:
			warnings++
		}
	}
	if p.FailOn == "none" {
		return nil
	}
	if errors > 0 {
		reasons = append(reasons, fmt.Sprintf("%d check errors", errors))
	}
	if p.FailOn == "warn" && warnings > 0 {
		reasons = append(reasons, fmt.Sprintf("%d check warnings", warnings))
	}
	return reasons
}

type Run struct {
	Results   []PageResult
	Policy    Policy
	ShapeRoot string
	Truncated bool
	// Hosts are the results of CheckHosts
	Hosts []HostResult
	// Color makes the text report use ANSI colors, the other formats ignore it
	Color bool
	// Rules are the site checks that ran, the JUnit report has a test case for each
	Rules []sitecheck.RuleInfo
	// Started and Duration are of the run itself: loading, crawling and
	// checking, not reading the spec. Zero when unknown, the formats leave them out.
	Started  time.Time
	Duration time.Duration
}

type Summary struct {
	Pages     int
	Validated int
	Checked   int
	Skipped   int
	Errors    int
	Failed    int
	// Hosts counts the probed hosts, HostsSkipped the ones that were not
	Hosts        int
	HostsFailed  int
	HostsSkipped int
}

func (r Run) Summary() (s Summary) {
	s.Pages = len(r.Results)
	for _, res := range r.Results {
		switch res.State {
		case StateValidated:
			s.Validated++
		case StateChecked:
			s.Checked++
		case StateSkipped:
			s.Skipped++
		case StateError:
			s.Errors++
		}
		if len(r.Policy.Breaks(res)) > 0 {
			s.Failed++
		}
	}
	for _, h := range r.Hosts {
		switch {
		case h.Skipped:
			s.HostsSkipped++
		case len(r.Policy.BreaksHost(h)) > 0:
			s.Hosts++
			s.HostsFailed++
		default:
			s.Hosts++
		}
	}
	return s
}

// ExitCode is 0 for a clean run, 2 if a page could not be validated, the
// crawl was cut short or nothing was validated, 3 if the policy is broken.
func (r Run) ExitCode() int {
	s := r.Summary()
	switch {
	case s.Errors > 0, r.Truncated, s.Validated+s.Checked == 0:
		return 2
	case s.Failed > 0, s.HostsFailed > 0:
		return 3
	}
	return 0
}

// Problems are the reasons a run exits 2 that no page can be blamed for
func (r Run) Problems() (problems []string) {
	if r.Truncated {
		problems = append(problems, "crawl truncated: max pages reached")
	}
	if s := r.Summary(); s.Validated+s.Checked == 0 {
		problems = append(problems, "no page was validated")
	}
	return problems
}

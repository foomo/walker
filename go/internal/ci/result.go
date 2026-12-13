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
	// LinkSets are the urls the page links to for the linked-from rules
	LinkSets []vo.LinkSet
	// RefSets are the urls the page names for the reciprocal and sitemap rules
	RefSets []vo.RefSet
	// Sitemaps are the sitemaps of a probe, read for the sitemap rules that
	// compare them with the pages
	Sitemaps []vo.SitemapSet
	// Start is a start page of the crawl, the click-depth rules count from it
	Start bool
	// Vitals is what the web-vitals and ttfb rules measured, nil if neither ran
	Vitals *vo.WebVitals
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

// Level is the level of a finding, whether a shape or a check reports it.
type Level string

const (
	LevelError Level = "error"
	LevelWarn  Level = "warn"
	LevelInfo  Level = "info"
)

// LevelOf is the level of a shape finding's severity or of a check finding's
// level, which spell a warning differently.
func LevelOf[T semanticshape.Severity | vo.ValidationLevel](v T) Level {
	switch any(v) {
	case semanticshape.SeverityError, vo.ValidationLevelError:
		return LevelError
	case semanticshape.SeverityWarn, vo.ValidationLevelWarning:
		return LevelWarn
	}
	return LevelInfo
}

// FailOn is the lowest level of findings that fails a page or a host.
type FailOn string

const (
	FailOnError FailOn = "error"
	FailOnWarn  FailOn = "warn"
	FailOnNone  FailOn = "none"
)

// Valid reports whether f is one of the constants, or empty for FailOnError.
func (f FailOn) Valid() bool {
	switch f {
	case "", FailOnError, FailOnWarn, FailOnNone:
		return true
	}
	return false
}

// ReasonKind says what broke the policy.
type ReasonKind int

const (
	// ReasonFindings are findings of a level that fails
	ReasonFindings ReasonKind = iota + 1
	// ReasonScore is a shape score below the minimum
	ReasonScore
)

// Reason is one way a page or a host breaks the policy.
type Reason struct {
	Kind ReasonKind
	Text string
}

func (r Reason) String() string { return r.Text }

// ReasonTexts are the texts of the reasons, nil if there are none.
func ReasonTexts(reasons []Reason) []string {
	if len(reasons) == 0 {
		return nil
	}
	texts := make([]string, len(reasons))
	for i, r := range reasons {
		texts[i] = r.Text
	}
	return texts
}

// Policy decides when a validated page fails. An empty FailOn means
// FailOnError. MinScore is a percentage, 0 turns it off.
type Policy struct {
	FailOn   FailOn
	MinScore float64
}

// Fails reports whether a finding of the level breaks the policy.
func (p Policy) Fails(level Level) bool {
	switch p.FailOn {
	case FailOnNone:
		return false
	case FailOnWarn:
		return level == LevelError || level == LevelWarn
	}
	return level == LevelError
}

// Breaks returns why the page fails the policy, nothing for a page that
// passes or was not validated.
func (p Policy) Breaks(r PageResult) []Reason {
	if r.State == StateError {
		return nil
	}
	var reasons []Reason
	if r.State == StateValidated && r.Report != nil {
		reasons = p.shapeReasons(r.Report)
	}
	return append(reasons, p.checkReasons(r.Checks)...)
}

// BreaksHost returns why the host fails the policy.
func (p Policy) BreaksHost(h HostResult) []Reason {
	return p.checkReasons(h.Checks)
}

func findingsReason(format string, n int) Reason {
	return Reason{Kind: ReasonFindings, Text: fmt.Sprintf(format, n)}
}

func (p Policy) shapeReasons(report *semanticshape.Report) []Reason {
	var reasons []Reason
	if n := report.Count(semanticshape.SeverityError); n > 0 && p.Fails(LevelError) {
		reasons = append(reasons, findingsReason("%d error findings", n))
	}
	if n := report.Count(semanticshape.SeverityWarn); n > 0 && p.Fails(LevelWarn) {
		reasons = append(reasons, findingsReason("%d warn findings", n))
	}
	if p.MinScore > 0 && report.Score != nil && report.Score.Max > 0 && report.Percent() < p.MinScore {
		reasons = append(reasons, Reason{Kind: ReasonScore, Text: fmt.Sprintf("score %.1f%% is below %g%%", report.Percent(), p.MinScore)})
	}
	return reasons
}

func (p Policy) checkReasons(checks []vo.CheckFinding) []Reason {
	var failed, warned int
	for _, f := range checks {
		switch LevelOf(f.Level) {
		case LevelError:
			failed++
		case LevelWarn:
			warned++
		}
	}
	var reasons []Reason
	if failed > 0 && p.Fails(LevelError) {
		reasons = append(reasons, findingsReason("%d check errors", failed))
	}
	if warned > 0 && p.Fails(LevelWarn) {
		reasons = append(reasons, findingsReason("%d check warnings", warned))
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

	// PagesFailed, PagesSkipped and PagesPassed split Pages: a page that could
	// not be checked or broke the policy is failed, else a skipped one is
	// skipped, the rest passed
	PagesFailed  int
	PagesSkipped int
	PagesPassed  int
	// HostsPassed is the hosts that were probed and did not break the policy
	HostsPassed int
	// ChecksFailed and ChecksPassed count rule evaluations: a rule with a
	// finding on a page or host is one failed, a rule that ran without one is
	// one passed
	ChecksFailed int
	ChecksPassed int
	// FindingErrors, FindingWarnings and FindingInfos count every finding of
	// every page and host, shape and check
	FindingErrors   int
	FindingWarnings int
	FindingInfos    int
}

// Findings is the number of findings of all levels
func (s Summary) Findings() int { return s.FindingErrors + s.FindingWarnings + s.FindingInfos }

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
		broken := len(r.Policy.Breaks(res)) > 0
		if broken {
			s.Failed++
		}
		switch {
		case broken || res.State == StateError:
			s.PagesFailed++
		case res.State == StateSkipped:
			s.PagesSkipped++
		default:
			s.PagesPassed++
		}
		s.countChecks(res.Ran, res.Checks)
		if res.Report != nil {
			for _, f := range res.Report.Findings {
				s.countFinding(LevelOf(f.Severity))
			}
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
			s.HostsPassed++
		}
		s.countChecks(h.Ran, h.Checks)
	}
	return s
}

func (s *Summary) countFinding(level Level) {
	switch level {
	case LevelError:
		s.FindingErrors++
	case LevelWarn:
		s.FindingWarnings++
	case LevelInfo:
		s.FindingInfos++
	}
}

func (s *Summary) countChecks(ran []string, checks []vo.CheckFinding) {
	failed := map[string]bool{}
	for _, f := range checks {
		failed[f.Rule] = true
		s.countFinding(LevelOf(f.Level))
	}
	s.ChecksFailed += len(failed)
	s.ChecksPassed += len(sitecheck.Outcome{Findings: checks, Ran: ran}.Passed())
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

package check

import (
	"fmt"
	"io"
	"time"

	"github.com/foomo/walker/go/internal/ci"
	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
)

// State is what happened to a page.
type State string

const (
	// StateChecked: the page was fetched and checked, with its shape if the
	// spec has shapes
	StateChecked State = "checked"
	// StateSkipped: a crawled url that is not a page to check - it did not
	// load, or is not html
	StateSkipped State = "skipped"
	// StateError: the page could not be checked
	StateError State = "error"
)

// Finding is a rule that a page broke.
type Finding struct {
	// Kind is "shape" or "check"
	Kind string
	// Level is "error", "warn" or "info"
	Level string
	// Rule is the shape rule or the id of the check
	Rule string
	// Tags are the free-form tags of a check or of the shape element, eg the
	// criteria it serves
	Tags    []string
	Message string
	// Source is the shape file and line of a shape finding; for a check of a
	// subresource it is the page that referenced the url
	Source string
	// URL is the url the finding is about: for a check, the request or the
	// redirect hop that broke the rule
	URL string
}

// Check is a rule that ran and found nothing.
type Check struct {
	ID   string
	Tags []string
}

// Score is the shape score of a page.
type Score struct {
	Points, Max int
	Percent     float64
}

// Page is the result for one url.
type Page struct {
	URL    string
	Status int
	Group  string
	State  State
	// Reason is why a page was skipped or could not be checked
	Reason string
	// Probe is a url that was fetched for the checks only, not a page
	Probe bool
	// Score is nil when no shape applied to the page
	Score    *Score
	Findings []Finding
	// Passed are the ids of the checks that ran on the page and found nothing; a
	// check that did not apply to it (a probe-only check on a page) is in neither
	Passed []string
	// PassedChecks are the same checks as Passed, with their tags
	PassedChecks []Check
	// Vitals is what the web-vitals and ttfb rules measured, nil if neither ran
	Vitals *Vitals
	// Failed is true if the page broke the policy or could not be checked
	Failed bool
	// Reasons is why the page broke the policy
	Reasons []string
}

// Host is the result of the host checks (TLS versions, certificate, ALPN) of
// one host: the hosts the spec lists, and the ones its ownhosts cover that the
// pages touched. Result.Hosts is empty without host rules.
type Host struct {
	Host string
	// Skipped is a host found on a page that the spec does not own, it is not probed
	Skipped bool
	Reason  string
	// Findings, with Kind "check" and the host as URL
	Findings []Finding
	// Passed are the ids of the host checks that ran and found nothing
	Passed []string
	// PassedChecks are the same checks as Passed, with their tags
	PassedChecks []Check
	// Failed is true if the host broke the policy
	Failed  bool
	Reasons []string
}

// Summary counts the pages of a result.
type Summary struct {
	Pages, Checked, Skipped, Errors, Failed int
	// Hosts counts the probed hosts, HostsSkipped the ones that were not
	Hosts, HostsFailed, HostsSkipped int
}

// Result is what Pages and Crawl return. Pages, Hosts and Truncated are for the
// caller to read; the methods describe the run as it was, so a caller that
// filters or changes the fields still gets the exit code, summary, failures and
// report of the whole run.
type Result struct {
	Pages     []Page
	Hosts     []Host
	Truncated bool

	run ci.Run
}

func newResult(spec *Spec, policy ci.Policy, results []ci.PageResult, hosts []ci.HostResult, truncated bool, started time.Time) *Result {
	run := ci.Run{Results: results, Hosts: hosts, Policy: policy, ShapeRoot: spec.shapesDir, Truncated: truncated, Started: started, Duration: time.Since(started)}
	if spec.checks != nil {
		run.Rules = spec.checks.Active()
	}
	tags := map[string][]string{}
	for _, rule := range run.Rules {
		tags[rule.ID] = rule.Tags
	}
	res := &Result{Truncated: truncated, run: run}
	for _, r := range results {
		res.Pages = append(res.Pages, convertPage(r, policy, tags))
	}
	for _, h := range hosts {
		res.Hosts = append(res.Hosts, convertHost(h, policy, tags))
	}
	return res
}

func passedChecks(ids []string, tags map[string][]string) (checks []Check) {
	for _, id := range ids {
		checks = append(checks, Check{ID: id, Tags: tags[id]})
	}
	return checks
}

func convertHost(h ci.HostResult, policy ci.Policy, tags map[string][]string) Host {
	host := Host{Host: h.Host, Skipped: h.Skipped, Reason: h.Reason, Reasons: ci.ReasonTexts(policy.BreaksHost(h)), Passed: sitecheck.Outcome{Findings: h.Checks, Ran: h.Ran}.Passed()}
	for _, f := range h.Checks {
		host.Findings = append(host.Findings, checkFinding(f))
	}
	host.PassedChecks = passedChecks(host.Passed, tags)
	host.Failed = len(host.Reasons) > 0
	return host
}

func convertPage(r ci.PageResult, policy ci.Policy, tags map[string][]string) Page {
	state := StateChecked
	switch r.State {
	case ci.StateSkipped:
		state = StateSkipped
	case ci.StateError:
		state = StateError
	}
	p := Page{URL: r.URL, Status: r.Status, Group: r.Group, State: state, Reason: r.Reason, Probe: r.Probe}
	if r.Report != nil {
		if r.Report.Score != nil {
			p.Score = &Score{Points: r.Report.Score.Points, Max: r.Report.Score.Max, Percent: r.Report.Percent()}
		}
		for _, f := range r.Report.Findings {
			p.Findings = append(p.Findings, Finding{Kind: "shape", Level: string(ci.LevelOf(f.Severity)), Rule: f.Rule, Tags: f.Tags, Message: f.Message, Source: f.Source, URL: r.URL})
		}
	}
	for _, f := range r.Checks {
		p.Findings = append(p.Findings, checkFinding(f))
	}
	p.Passed = sitecheck.Outcome{Findings: r.Checks, Ran: r.Ran}.Passed()
	p.PassedChecks = passedChecks(p.Passed, tags)
	p.Vitals = vitalsFromInternal(r.Vitals)
	p.Reasons = ci.ReasonTexts(policy.Breaks(r))
	p.Failed = state == StateError || len(p.Reasons) > 0
	return p
}

func checkFinding(f vo.CheckFinding) Finding {
	return Finding{Kind: "check", Level: string(ci.LevelOf(f.Level)), Rule: f.Rule, Tags: f.Tags, Message: f.Message, Source: f.Source, URL: f.URL}
}

// Duration is how long the run took: loading, crawling and the host checks.
func (r *Result) Duration() time.Duration { return r.run.Duration }

// ExitCode is 0 for a clean result, 2 if a page could not be checked, the crawl
// was cut short or nothing was checked, and 3 if the policy is broken.
func (r *Result) ExitCode() int { return r.run.ExitCode() }

// Failed is true if ExitCode is not 0.
func (r *Result) Failed() bool { return r.ExitCode() != 0 }

func (r *Result) Summary() Summary {
	s := r.run.Summary()
	return Summary{
		Pages: s.Pages, Checked: s.Validated + s.Checked, Skipped: s.Skipped, Errors: s.Errors, Failed: s.Failed,
		Hosts: s.Hosts, HostsFailed: s.HostsFailed, HostsSkipped: s.HostsSkipped,
	}
}

// Failures is one line per reason the result is not clean: a page that could
// not be checked, a finding that breaks the policy, a score below the minimum,
// a truncated crawl. Ready for t.Error.
func (r *Result) Failures() []string {
	policy := r.run.Policy
	checkFailures := func(lines []string, checks []vo.CheckFinding) []string {
		for _, f := range checks {
			if policy.Fails(ci.LevelOf(f.Level)) {
				lines = append(lines, fmt.Sprintf("%s: %s: %s", f.URL, f.Rule, f.Message))
			}
		}
		return lines
	}
	var lines []string
	for _, res := range r.run.Results {
		if res.State == ci.StateError {
			lines = append(lines, fmt.Sprintf("%s: %s", res.URL, res.Reason))
		}
		if res.Report != nil {
			for _, f := range res.Report.Findings {
				if policy.Fails(ci.LevelOf(f.Severity)) {
					lines = append(lines, fmt.Sprintf("%s: %s: %s", res.URL, f.Rule, f.Message))
				}
			}
		}
		lines = checkFailures(lines, res.Checks)
		for _, reason := range policy.Breaks(res) {
			if reason.Kind == ci.ReasonScore {
				lines = append(lines, fmt.Sprintf("%s: %s", res.URL, reason.Text))
			}
		}
	}
	for _, h := range r.run.Hosts {
		lines = checkFailures(lines, h.Checks)
	}
	return append(lines, r.run.Problems()...)
}

// WriteColor prints the text report with ANSI colors: passes green, errors red,
// warnings yellow, what was not looked at dim. Use it when w is a terminal.
func (r *Result) WriteColor(w io.Writer) error {
	run := r.run
	run.Color = true
	return ci.FormatText(w, run)
}

// Write prints the result as text, json, junit or github (workflow commands).
func (r *Result) Write(w io.Writer, format string) error {
	formatter, err := ci.FormatterFor(format)
	if err != nil {
		return err
	}
	return formatter(w, r.run)
}

package ci

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/foomo/walker/go/internal/vo"
)

const (
	ansiBold   = "1"
	ansiDim    = "2"
	ansiRed    = "31"
	ansiGreen  = "32"
	ansiYellow = "33"
	ansiCyan   = "36"
)

type painter struct{ on bool }

func (p painter) paint(code, s string) string {
	if !p.on {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

// FormatText writes the report for people: the url or host, the shape report,
// a line for every check that ran, and why a page failed. With run.Color the
// lines are colored: passes green, errors red, warnings yellow, what was not
// looked at dim.
func FormatText(w io.Writer, run Run) error {
	out := &errWriter{w: w}
	p := painter{run.Color}
	tags := map[string][]string{}
	for _, rule := range run.Rules {
		tags[rule.ID] = rule.Tags
	}
	line := func(code, format string, args ...any) {
		out.printf("%s\n", p.paint(code, fmt.Sprintf(format, args...)))
	}

	for _, r := range run.Results {
		line(ansiBold, "%s", r.URL)
		switch r.State {
		case StateValidated:
			if r.Report != nil {
				r.Report.Print(out)
			}
		case StateSkipped:
			line(ansiDim, "skipped: %s", r.Reason)
		case StateError:
			line(ansiRed, "error: %s", r.Reason)
		}
		checkLines(out, p, r.Ran, r.Checks, tags)
		if reasons := run.Policy.Breaks(r); len(reasons) > 0 {
			line(ansiRed, "failed: %s", strings.Join(reasons, ", "))
		}
		out.printf("\n")
	}
	for _, h := range run.Hosts {
		line(ansiBold, "host %s", h.Host)
		if h.Skipped {
			line(ansiDim, "not checked: %s", h.Reason)
		}
		checkLines(out, p, h.Ran, h.Checks, tags)
		if reasons := run.Policy.BreaksHost(h); len(reasons) > 0 {
			line(ansiRed, "failed: %s", strings.Join(reasons, ", "))
		}
		out.printf("\n")
	}
	for _, problem := range run.Problems() {
		line(ansiRed, "%s", problem)
	}
	s := run.Summary()
	checked := ""
	if s.Checked > 0 {
		checked = fmt.Sprintf("checked %d, ", s.Checked)
	}
	code := ansiGreen
	if s.Failed > 0 || s.Errors > 0 {
		code = ansiRed
	}
	line(code, "pages %d, validated %d, %sskipped %d, errors %d, failed %d", s.Pages, s.Validated, checked, s.Skipped, s.Errors, s.Failed)
	if len(run.Hosts) > 0 {
		code = ansiGreen
		if s.HostsFailed > 0 {
			code = ansiRed
		}
		line(code, "hosts %d, failed %d, not checked %d", s.Hosts, s.HostsFailed, s.HostsSkipped)
	}
	if run.Duration > 0 {
		line(ansiDim, "done in %s", run.Duration.Round(100*time.Millisecond))
	}
	return out.err
}

// checkLines prints the checks of a page or host in the order of the rules: a
// green line for each that ran and found nothing, the findings of the others.
// Findings of rules that are not in ran come last.
func checkLines(out *errWriter, p painter, ran []string, findings []vo.CheckFinding, tags map[string][]string) {
	byRule := map[string][]vo.CheckFinding{}
	for _, f := range findings {
		byRule[f.Rule] = append(byRule[f.Rule], f)
	}
	finding := func(f vo.CheckFinding) {
		code := ansiCyan
		switch f.Level {
		case vo.ValidationLevelError:
			code = ansiRed
		case vo.ValidationLevelWarning:
			code = ansiYellow
		}
		out.printf("%s\n", p.paint(code, fmt.Sprintf("check %s %s: %s (%s)", f.Level, ruleLabel(f), f.Message, where(f))))
	}
	seen := map[string]bool{}
	for _, id := range ran {
		seen[id] = true
		if failed, ok := byRule[id]; ok {
			for _, f := range failed {
				finding(f)
			}
			continue
		}
		out.printf("%s\n", p.paint(ansiGreen, "check ok "+label(id, tags[id])))
	}
	for _, f := range findings {
		if !seen[f.Rule] {
			finding(f)
		}
	}
}

// label is the id of a check followed by its tags in brackets, if it has any
func label(id string, tags []string) string {
	if len(tags) == 0 {
		return id
	}
	return id + " [" + strings.Join(tags, ", ") + "]"
}

func ruleLabel(f vo.CheckFinding) string { return label(f.Rule, f.Tags) }

// where is the url of a finding, followed by the page that referenced it
func where(f vo.CheckFinding) string {
	if f.Source == "" {
		return f.URL
	}
	return f.URL + ", on " + f.Source
}

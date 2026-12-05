package ci

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/foomo/walker/go/internal/vo"
)

const (
	ansiBold       = "1"
	ansiDim        = "2"
	ansiRed        = "31"
	ansiGreen      = "32"
	ansiYellow     = "33"
	ansiBoldRed    = "1;31"
	ansiBoldYellow = "1;33"
	ansiBoldGreen  = "1;32"
)

const (
	iconPassed  = "✅"
	iconError   = "❌"
	iconWarning = "⚠️"
	iconInfo    = "ℹ️"
	iconSkipped = "⏭️"

	bullet       = "  • "
	summaryLabel = 11
)

type painter struct{ on bool }

func (p painter) paint(code, s string) string {
	if !p.on || code == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

// textLine is one bulleted line of a page or host section. A finding that
// repeats is one line whose count grows.
type textLine struct {
	code, icon, text string
	count            int
}

func (l *textLine) render(p painter) string {
	text := l.text
	if l.count > 1 {
		text += " (×" + strconv.Itoa(l.count) + ")"
	}
	if l.icon != "" {
		text = l.icon + " " + text
	}
	return p.paint(l.code, bullet+text)
}

// section collects the lines of a page or host, merging findings that are
// identical in level, rule, message, url and source
type section struct {
	lines []*textLine
	index map[string]*textLine
}

func (s *section) add(code, icon, text string) {
	s.lines = append(s.lines, &textLine{code: code, icon: icon, text: text, count: 1})
}

func (s *section) addFinding(level, rule, message, url, source, code, icon, text string) {
	key := strings.Join([]string{level, rule, message, url, source}, "\x00")
	if l, ok := s.index[key]; ok {
		l.count++
		return
	}
	if s.index == nil {
		s.index = map[string]*textLine{}
	}
	s.add(code, icon, text)
	s.index[key] = s.lines[len(s.lines)-1]
}

// FormatText writes the report for people: a section for every page and host
// with a bulleted line per check that ran, per finding and per state, then a
// summary. With run.Color the lines are colored: passes green, errors red,
// warnings yellow, what was not looked at dim.
func FormatText(w io.Writer, run Run) error {
	out := &errWriter{w: w}
	p := painter{run.Color}
	tags := map[string][]string{}
	for _, rule := range run.Rules {
		tags[rule.ID] = rule.Tags
	}
	flush := func(heading string, s *section) {
		out.printf("%s\n", p.paint(ansiBold, heading))
		for _, l := range s.lines {
			out.printf("%s\n", l.render(p))
		}
		out.printf("\n")
	}

	for _, r := range run.Results {
		var s section
		switch r.State {
		case StateSkipped:
			s.add(ansiDim, iconSkipped, "skipped: "+r.Reason)
		case StateError:
			s.add(ansiRed, iconError, "error: "+r.Reason)
		}
		if r.Report != nil && r.Report.Score != nil && r.Report.Score.Max > 0 {
			s.add("", "", fmt.Sprintf("score %s%% (%d/%d)", percentText(r.Report.Percent()), r.Report.Score.Points, r.Report.Score.Max))
		}
		checkLines(&s, r.Ran, r.Checks, tags)
		for _, line := range vitalsLines(r.Vitals) {
			s.add("", "", line)
		}
		if r.State == StateValidated && r.Report != nil {
			shapeLines(&s, r.URL, r.Report)
		}
		if reasons := run.Policy.Breaks(r); len(reasons) > 0 {
			s.add(ansiRed, iconError, "failed: "+strings.Join(reasons, ", "))
		}
		flush(r.URL, &s)
	}
	for _, h := range run.Hosts {
		var s section
		if h.Skipped {
			s.add(ansiDim, iconSkipped, "not checked: "+h.Reason)
		}
		checkLines(&s, h.Ran, h.Checks, tags)
		if reasons := run.Policy.BreaksHost(h); len(reasons) > 0 {
			s.add(ansiRed, iconError, "failed: "+strings.Join(reasons, ", "))
		}
		flush("host "+h.Host, &s)
	}
	problems := run.Problems()
	for _, problem := range problems {
		out.printf("%s\n", p.paint(ansiRed, problem))
	}
	if len(problems) > 0 {
		out.printf("\n")
	}
	printSummary(out, p, run)
	return out.err
}

// checkLines adds the checks of a page or host in the order of the rules: a
// line for each that ran and found nothing, the findings of the others.
// Findings of rules that are not in ran come last.
func checkLines(s *section, ran []string, findings []vo.CheckFinding, tags map[string][]string) {
	byRule := map[string][]vo.CheckFinding{}
	for _, f := range findings {
		byRule[f.Rule] = append(byRule[f.Rule], f)
	}
	finding := func(f vo.CheckFinding) {
		code, icon := levelStyle(string(f.Level))
		s.addFinding(string(f.Level), f.Rule, f.Message, f.URL, f.Source, code, icon, findingText(f.Rule, f.Tags, f.Message, where(f)))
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
		s.add(ansiGreen, iconPassed, label(id, tags[id]))
	}
	for _, f := range findings {
		if !seen[f.Rule] {
			finding(f)
		}
	}
}

func shapeLines(s *section, url string, report *semanticshape.Report) {
	for _, f := range report.Findings {
		code, icon := levelStyle(string(f.Severity))
		s.addFinding(string(f.Severity), f.Rule, f.Message, url, f.Source, code, icon, findingText(f.Rule, f.Tags, f.Message, f.Source))
	}
}

func levelStyle(level string) (code, icon string) {
	switch level {
	case "error":
		return ansiRed, iconError
	case "warning", "warn":
		return ansiYellow, iconWarning
	}
	return ansiDim, iconInfo
}

// findingText is "rule [tags]: message (where)"
func findingText(rule string, tags []string, message, where string) string {
	text := label(rule, tags) + ": " + message
	if where != "" {
		text += " (" + where + ")"
	}
	return text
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

// percentText is a percentage with at most one decimal: 80, 83.3
func percentText(v float64) string {
	return strconv.FormatFloat(float64(int(v*10+0.5))/10, 'f', -1, 64)
}

func printSummary(out *errWriter, p painter, run Run) {
	s := run.Summary()
	count := func(n int, word, code string) string {
		text := fmt.Sprintf("%d %s", n, word)
		if code == "" {
			return text
		}
		return p.paint(code, text)
	}
	row := func(label string, parts ...string) {
		out.printf("%-*s%s\n", summaryLabel, label, strings.Join(parts, ", "))
	}
	// parts of a row are in the order failed, skipped, passed, total; zero is left out
	parts := func(failed, skipped, passed, total int) []string {
		var out []string
		if failed > 0 {
			out = append(out, count(failed, "failed", ansiBoldRed))
		}
		if skipped > 0 {
			out = append(out, count(skipped, "skipped", ansiBoldYellow))
		}
		if passed > 0 {
			out = append(out, count(passed, "passed", ansiBoldGreen))
		}
		return append(out, count(total, "total", ""))
	}

	row("Pages:", parts(s.PagesFailed, s.PagesSkipped, s.PagesPassed, s.Pages)...)
	if len(run.Hosts) > 0 {
		row("Hosts:", parts(s.HostsFailed, s.HostsSkipped, s.HostsPassed, len(run.Hosts))...)
	}
	if checks := s.ChecksFailed + s.ChecksPassed; checks > 0 {
		row("Checks:", parts(s.ChecksFailed, 0, s.ChecksPassed, checks)...)
	}
	if total := s.Findings(); total > 0 {
		var levels []string
		if s.FindingErrors > 0 {
			levels = append(levels, count(s.FindingErrors, plural("error", s.FindingErrors), ""))
		}
		if s.FindingWarnings > 0 {
			levels = append(levels, count(s.FindingWarnings, plural("warning", s.FindingWarnings), ""))
		}
		if s.FindingInfos > 0 {
			levels = append(levels, count(s.FindingInfos, "info", ""))
		}
		row("Findings:", append(levels, count(total, "total", ""))...)
	}
	if run.Duration > 0 {
		row("Time:", durationText(run.Duration))
	}
}

func plural(word string, n int) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

func durationText(d time.Duration) string {
	if d = d.Round(time.Millisecond); d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fs", d.Round(100*time.Millisecond).Seconds())
}

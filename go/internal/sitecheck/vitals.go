package sitecheck

import (
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/foomo/walker/go/internal/vo"
)

// Metrics is what one Lighthouse run measured. Missing lists the audits the
// report did not have, so a rule that needs one fails instead of passing.
type Metrics struct {
	Version     string
	LCP         time.Duration
	FCP         time.Duration
	TBT         time.Duration
	LongestTask time.Duration
	CLS         float64
	// Score is the performance score, 0 to 100
	Score      float64
	LCPElement *vo.VitalsElement
	Shifts     []vo.VitalsElement
	// Requests is the network log of the load
	Requests []NetworkRequest
	Missing  []string
}

// AuditOptions say how a page is audited.
type AuditOptions struct {
	FormFactor string
	Header     http.Header
}

// VitalsPlan is how a web-vitals rule wants its pages audited.
type VitalsPlan struct {
	FormFactor  string
	Runs        int
	SendHeaders bool
}

func (t PageTarget) VitalsPlan() VitalsPlan {
	plan := VitalsPlan{FormFactor: t.rule.FormFactor, Runs: t.rule.Runs, SendHeaders: t.rule.SendHeaders}
	if plan.FormFactor == "" {
		plan.FormFactor = "mobile"
	}
	if plan.Runs < 1 {
		plan.Runs = 1
	}
	return plan
}

// CheckVersion is the finding for a Lighthouse of another major version than
// the rule's lighthouse-major, false if it matches or the rule has none.
func (t PageTarget) CheckVersion(version string) (vo.CheckFinding, bool) {
	want := t.rule.LighthouseMajor
	if want == nil {
		return vo.CheckFinding{}, false
	}
	major, err := strconv.Atoi(strings.SplitN(version, ".", 2)[0])
	if err == nil && major == *want {
		return vo.CheckFinding{}, false
	}
	return t.rule.finding(t.URL, "lighthouse %s ran, the rule wants major version %d", version, *want), true
}

func (t PageTarget) judged(runs []Metrics) []Metrics {
	if n := t.VitalsPlan().Runs; n < len(runs) {
		return runs[:n]
	}
	return runs
}

func medianOf[T ~int64 | ~float64](values []T) T {
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	n := len(sorted)
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}

func collect[T any](runs []Metrics, get func(Metrics) T) []T {
	out := make([]T, len(runs))
	for i, m := range runs {
		out[i] = get(m)
	}
	return out
}

func maxOf[T ~int64 | ~float64](values []T) T {
	return slices.Max(values)
}

func shortDuration(d time.Duration) string { return d.Round(time.Millisecond).String() }

func number(v float64, decimals int) string {
	return strconv.FormatFloat(v, 'f', decimals, 64)
}

func trimmed(v float64, decimals int) string {
	s := number(v, decimals)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

// Summary is what the runs measured, as the result shows it: medians, the
// longest task of all runs, the LCP element of the first run that had one.
func (t PageTarget) Summary(runs []Metrics) vo.WebVitals {
	runs = t.judged(runs)
	plan := t.VitalsPlan()
	out := vo.WebVitals{FormFactor: plan.FormFactor, Runs: len(runs)}
	if len(runs) == 0 {
		return out
	}
	out.LighthouseVersion = runs[0].Version
	out.LCP = medianOf(collect(runs, func(m Metrics) time.Duration { return m.LCP }))
	out.FCP = medianOf(collect(runs, func(m Metrics) time.Duration { return m.FCP }))
	out.TBT = medianOf(collect(runs, func(m Metrics) time.Duration { return m.TBT }))
	out.CLS = medianOf(collect(runs, func(m Metrics) float64 { return m.CLS }))
	out.Score = medianOf(collect(runs, func(m Metrics) float64 { return m.Score }))
	out.LongestTask = maxOf(collect(runs, func(m Metrics) time.Duration { return m.LongestTask }))
	for _, m := range runs {
		if m.LCPElement != nil {
			out.LCPElement = *m.LCPElement
			break
		}
	}
	return out
}

// CheckVitals judges the first runs of the rule: the budgets with a median on
// the median of the runs, the ones that say "no single" on every run.
func (t PageTarget) CheckVitals(runs []Metrics) []vo.CheckFinding {
	runs = t.judged(runs)
	if len(runs) == 0 {
		return nil
	}
	rule, ff := t.rule, t.VitalsPlan().FormFactor
	var out []vo.CheckFinding
	reported := map[string]bool{}
	missing := func(audit string) bool {
		for _, m := range runs {
			if slices.Contains(m.Missing, audit) {
				if !reported[audit] {
					reported[audit] = true
					out = append(out, rule.finding(t.URL, "lighthouse output has no %s audit", auditLabel(audit)))
				}
				return true
			}
		}
		return false
	}
	add := func(format string, args ...any) { out = append(out, rule.finding(t.URL, format, args...)) }

	if rule.MaxLCP != nil && !missing("largest-contentful-paint") {
		if got := medianOf(collect(runs, func(m Metrics) time.Duration { return m.LCP })); got > *rule.MaxLCP {
			add("LCP %s, at most %s (%s)", shortDuration(got), shortDuration(*rule.MaxLCP), ff)
		}
	}
	if rule.MaxLCPWorst != nil && !missing("largest-contentful-paint") {
		if got := maxOf(collect(runs, func(m Metrics) time.Duration { return m.LCP })); got > *rule.MaxLCPWorst {
			add("LCP %s in the slowest of %d runs, at most %s (%s)", shortDuration(got), len(runs), shortDuration(*rule.MaxLCPWorst), ff)
		}
	}
	if rule.MaxFCP != nil && !missing("first-contentful-paint") {
		if got := medianOf(collect(runs, func(m Metrics) time.Duration { return m.FCP })); got > *rule.MaxFCP {
			add("FCP %s, at most %s (%s)", shortDuration(got), shortDuration(*rule.MaxFCP), ff)
		}
	}
	if rule.MaxTBT != nil && !missing("total-blocking-time") {
		if got := medianOf(collect(runs, func(m Metrics) time.Duration { return m.TBT })); got > *rule.MaxTBT {
			add("TBT %s, at most %s (%s)", shortDuration(got), shortDuration(*rule.MaxTBT), ff)
		}
	}
	if rule.MaxCLS != nil && !missing("cumulative-layout-shift") {
		if got := medianOf(collect(runs, func(m Metrics) float64 { return m.CLS })); got > *rule.MaxCLS {
			add("CLS %s, at most %s (%s)", trimmed(got, 3), trimmed(*rule.MaxCLS, 3), ff)
		}
	}
	if rule.MinScore != nil && !missing("categories.performance") {
		if got := medianOf(collect(runs, func(m Metrics) float64 { return m.Score })); got < float64(*rule.MinScore) {
			add("performance score %s, at least %d (%s)", trimmed(got, 1), *rule.MinScore, ff)
		}
	}
	if rule.MaxTask != nil && !missing("long-tasks") {
		if got := maxOf(collect(runs, func(m Metrics) time.Duration { return m.LongestTask })); got > *rule.MaxTask {
			add("longest task %s, at most %s (%s)", shortDuration(got), shortDuration(*rule.MaxTask), ff)
		}
	}
	if rule.LCPElement != nil && !missing("largest-contentful-paint-element") {
		out = append(out, t.checkLCPElement(runs)...)
	}
	if len(rule.AllowOrigins) > 0 && !missing("network-requests") {
		out = append(out, t.checkOrigins(runs)...)
	}
	if rule.MaxDuplicateDownloads != nil && !missing("network-requests") {
		out = append(out, t.checkDuplicates(runs)...)
	}
	if rule.LCPElement != nil && rule.LCPElement.Preloaded && !missing("network-requests") {
		out = append(out, t.checkPreloaded(runs)...)
	}
	if len(rule.shiftForbidRe) > 0 && !missing("layout-shifts") {
		seen := map[string]bool{}
		for _, m := range runs {
			for _, shift := range m.Shifts {
				for _, re := range rule.shiftForbidRe {
					key := shift.Selector + "\x00" + re.String()
					if seen[key] || !(re.MatchString(shift.Selector) || re.MatchString(shift.Snippet)) {
						continue
					}
					seen[key] = true
					add("layout shift %s from %s matches forbidden %q", trimmed(shift.Score, 3), shift.Selector, re.String())
				}
			}
		}
	}
	return out
}

func (t PageTarget) checkLCPElement(runs []Metrics) []vo.CheckFinding {
	rule := t.rule
	var out []vo.CheckFinding
	var selectors []string
	seen := map[string]bool{}
	empty := false
	for _, m := range runs {
		el := m.LCPElement
		if el == nil {
			empty = true
			continue
		}
		if seen[el.Selector] {
			continue
		}
		seen[el.Selector] = true
		selectors = append(selectors, el.Selector)
		if len(rule.LCPElement.AllowTags) > 0 && !slices.ContainsFunc(rule.LCPElement.AllowTags, func(tag string) bool { return strings.EqualFold(tag, el.Tag) }) {
			out = append(out, rule.finding(t.URL, "LCP element %s (%s) is not one of %s", el.Tag, el.Selector, strings.Join(rule.LCPElement.AllowTags, ", ")))
		}
		for _, re := range rule.lcpForbidRe {
			if re.MatchString(el.Selector) || re.MatchString(el.Snippet) {
				out = append(out, rule.finding(t.URL, "LCP element %s matches forbidden %q", el.Selector, re.String()))
			}
		}
	}
	if empty {
		out = append(out, rule.finding(t.URL, "no LCP element was reported"))
	}
	if len(selectors) > 1 {
		sort.Strings(selectors)
		out = append(out, rule.finding(t.URL, "LCP element differs between runs: %s", strings.Join(selectors, ", ")))
	}
	return out
}

// auditLabel names an audit as the user will look for it: the LCP element is
// another audit in each Lighthouse major
func auditLabel(id string) string {
	if id == "largest-contentful-paint-element" {
		return id + " (Lighthouse 12) or lcp-breakdown-insight (Lighthouse 13)"
	}
	return id
}

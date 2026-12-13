package sitecheck

import (
	"testing"
	"time"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func targetOf(t *testing.T, ruleType, body string) PageTarget {
	t.Helper()
	r, err := loadOneRule("    type: " + ruleType + "\n    sample: 1\n" + body)
	require.NoError(t, err)
	targets := r.SelectPages(RuleType(ruleType), []string{"https://x/"})
	require.Len(t, targets, 1)
	return targets[0]
}

func lcpRuns(values ...float64) []Metrics {
	out := make([]Metrics, 0, len(values))
	for _, v := range values {
		out = append(out, Metrics{LCP: time.Duration(v * float64(time.Second))})
	}
	return out
}

func TestCheckVitals_MedianBudgets(t *testing.T) {
	lcp := targetOf(t, "web-vitals", "    max-lcp: 2.5s\n    runs: 3\n")
	assert.Equal(t, []string{"LCP 3s, at most 2.5s (mobile)"}, messages(lcp.CheckVitals(lcpRuns(2.0, 3.0, 9.0))))
	assert.Empty(t, lcp.CheckVitals(lcpRuns(2.0, 2.2, 9.0)), "the median resists one slow outlier")

	cls := targetOf(t, "web-vitals", "    max-cls: 0.1\n    form-factor: desktop\n")
	assert.Equal(t, []string{"CLS 0.14, at most 0.1 (desktop)"}, messages(cls.CheckVitals([]Metrics{{CLS: 0.14}})))
	assert.Empty(t, cls.CheckVitals([]Metrics{{CLS: 0.1}}))

	score := targetOf(t, "web-vitals", "    min-score: 90\n")
	assert.Equal(t, []string{"performance score 81, at least 90 (mobile)"}, messages(score.CheckVitals([]Metrics{{Score: 81}})))
	assert.Empty(t, score.CheckVitals([]Metrics{{Score: 90}}))

	tbt := targetOf(t, "web-vitals", "    max-tbt: 200ms\n    max-fcp: 1.5s\n")
	assert.Equal(t, []string{"FCP 1.8s, at most 1.5s (mobile)", "TBT 350ms, at most 200ms (mobile)"},
		messages(tbt.CheckVitals([]Metrics{{FCP: 1800 * time.Millisecond, TBT: 350 * time.Millisecond}})))
}

func TestCheckVitals_EvenRunsTakeTheMeanOfTheMiddle(t *testing.T) {
	lcp := targetOf(t, "web-vitals", "    max-lcp: 2.5s\n    runs: 4\n")
	assert.Equal(t, []string{"LCP 3s, at most 2.5s (mobile)"}, messages(lcp.CheckVitals(lcpRuns(1.0, 2.0, 4.0, 9.0))))
}

func TestCheckVitals_OnlyTheFirstRunsOfTheRuleCount(t *testing.T) {
	lcp := targetOf(t, "web-vitals", "    max-lcp: 2.5s\n    runs: 3\n")
	assert.Empty(t, lcp.CheckVitals(lcpRuns(2.0, 2.2, 2.4, 9.0, 9.0)))
}

func TestCheckVitals_Worst(t *testing.T) {
	worst := targetOf(t, "web-vitals", "    max-lcp-worst: 4s\n    runs: 3\n")
	assert.Equal(t, []string{"LCP 9s in the slowest of 3 runs, at most 4s (mobile)"}, messages(worst.CheckVitals(lcpRuns(2.0, 3.0, 9.0))))
	assert.Empty(t, worst.CheckVitals(lcpRuns(2.0, 3.0, 3.9)))
}

func TestCheckVitals_LongestTaskOfAnyRun(t *testing.T) {
	task := targetOf(t, "web-vitals", "    max-task: 150ms\n    runs: 3\n")
	runs := []Metrics{{LongestTask: 60 * time.Millisecond}, {LongestTask: 210 * time.Millisecond}, {LongestTask: 80 * time.Millisecond}}
	assert.Equal(t, []string{"longest task 210ms, at most 150ms (mobile)"}, messages(task.CheckVitals(runs)))
	assert.Empty(t, task.CheckVitals([]Metrics{{LongestTask: 150 * time.Millisecond}}))
}

func TestCheckVitals_LCPElement(t *testing.T) {
	tags := targetOf(t, "web-vitals", "    lcp-element: {allow-tags: [img, h1]}\n")
	div := &vo.VitalsElement{Tag: "div", Selector: "body > div.hero"}
	assert.Equal(t, []string{"LCP element div (body > div.hero) is not one of img, h1"}, messages(tags.CheckVitals([]Metrics{{LCPElement: div}})))
	assert.Empty(t, tags.CheckVitals([]Metrics{{LCPElement: &vo.VitalsElement{Tag: "img", Selector: "main > img"}}}))

	forbid := targetOf(t, "web-vitals", "    lcp-element: {forbid: [consent]}\n")
	layer := &vo.VitalsElement{Tag: "div", Selector: "#consent-layer"}
	assert.Equal(t, []string{`LCP element #consent-layer matches forbidden "consent"`}, messages(forbid.CheckVitals([]Metrics{{LCPElement: layer}})))
	snippet := &vo.VitalsElement{Tag: "div", Selector: "body > div", Snippet: `<div class="consent-wall">`}
	assert.Len(t, forbid.CheckVitals([]Metrics{{LCPElement: snippet}}), 1, "the snippet is tested as well")

	runs := targetOf(t, "web-vitals", "    lcp-element: {allow-tags: [img]}\n    runs: 2\n")
	a, b := &vo.VitalsElement{Tag: "img", Selector: "a"}, &vo.VitalsElement{Tag: "img", Selector: "b"}
	assert.Equal(t, []string{"LCP element differs between runs: a, b"}, messages(runs.CheckVitals([]Metrics{{LCPElement: a}, {LCPElement: b}})))
}

func TestCheckVitals_NoLCPElementIsAFinding(t *testing.T) {
	rule := targetOf(t, "web-vitals", "    lcp-element: {allow-tags: [img]}\n")
	assert.Equal(t, []string{"lighthouse output has no largest-contentful-paint-element (Lighthouse 12) or lcp-breakdown-insight (Lighthouse 13) audit"},
		messages(rule.CheckVitals([]Metrics{{Missing: []string{"largest-contentful-paint-element"}}})))
	assert.Equal(t, []string{"no LCP element was reported"}, messages(rule.CheckVitals([]Metrics{{}})))
}

func TestCheckVitals_ShiftCulprits(t *testing.T) {
	rule := targetOf(t, "web-vitals", "    forbid-shift: [banner]\n    runs: 2\n")
	runs := []Metrics{
		{Shifts: []vo.VitalsElement{{Selector: "#hero", Score: 0.01}}},
		{Shifts: []vo.VitalsElement{{Selector: "#promo-banner", Score: 0.08}}},
	}
	assert.Equal(t, []string{`layout shift 0.08 from #promo-banner matches forbidden "banner"`}, messages(rule.CheckVitals(runs)))
	assert.Empty(t, rule.CheckVitals(runs[:1]))
}

func TestCheckVitals_MissingAuditIsAFinding(t *testing.T) {
	task := targetOf(t, "web-vitals", "    max-task: 150ms\n")
	assert.Equal(t, []string{"lighthouse output has no long-tasks audit"}, messages(task.CheckVitals([]Metrics{{Missing: []string{"long-tasks"}}})))

	both := targetOf(t, "web-vitals", "    max-lcp: 2s\n    max-lcp-worst: 4s\n")
	assert.Equal(t, []string{"lighthouse output has no largest-contentful-paint audit"},
		messages(both.CheckVitals([]Metrics{{Missing: []string{"largest-contentful-paint"}}})), "one finding per missing audit, not per budget")
}

func TestVitalsPlanAndVersion(t *testing.T) {
	plain := targetOf(t, "web-vitals", "    max-lcp: 2s\n")
	assert.Equal(t, VitalsPlan{FormFactor: "mobile", Runs: 1}, plain.VitalsPlan())
	_, mismatch := plain.CheckVersion("11.0.0")
	assert.False(t, mismatch, "no lighthouse-major, no check")

	custom := targetOf(t, "web-vitals", "    max-lcp: 2s\n    form-factor: desktop\n    runs: 5\n    send-headers: true\n    lighthouse-major: 12\n")
	assert.Equal(t, VitalsPlan{FormFactor: "desktop", Runs: 5, SendHeaders: true}, custom.VitalsPlan())
	finding, mismatch := custom.CheckVersion("11.7.1")
	assert.True(t, mismatch)
	assert.Contains(t, finding.Message, "11.7.1")
	_, mismatch = custom.CheckVersion("12.3.0")
	assert.False(t, mismatch)
}

func TestVitalsSummary(t *testing.T) {
	rule := targetOf(t, "web-vitals", "    max-lcp: 2s\n    runs: 3\n    form-factor: desktop\n")
	first := &vo.VitalsElement{Tag: "img", Selector: "a"}
	runs := []Metrics{
		{Version: "12.1.0", LCP: 1 * time.Second, FCP: 500 * time.Millisecond, TBT: 100 * time.Millisecond, CLS: 0.01, Score: 90, LongestTask: 70 * time.Millisecond, LCPElement: first},
		{LCP: 3 * time.Second, FCP: 700 * time.Millisecond, TBT: 300 * time.Millisecond, CLS: 0.03, Score: 80, LongestTask: 200 * time.Millisecond},
		{LCP: 2 * time.Second, FCP: 600 * time.Millisecond, TBT: 200 * time.Millisecond, CLS: 0.02, Score: 85, LongestTask: 90 * time.Millisecond},
	}
	got := rule.Summary(runs)
	assert.Equal(t, vo.WebVitals{
		FormFactor: "desktop", Runs: 3, LighthouseVersion: "12.1.0",
		LCP: 2 * time.Second, FCP: 600 * time.Millisecond, TBT: 200 * time.Millisecond, LongestTask: 200 * time.Millisecond,
		CLS: 0.02, Score: 85, LCPElement: *first,
	}, got)
}

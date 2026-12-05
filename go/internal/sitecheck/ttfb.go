package sitecheck

import (
	"slices"
	"time"

	"github.com/foomo/walker/go/internal/vo"
)

const (
	defaultTTFBRequests   = 20
	defaultTTFBWarmup     = 1
	defaultTTFBPercentile = 75
)

// TTFBPlan is how many requests a ttfb rule measures per page and how many
// it sends first without counting them.
func (t PageTarget) TTFBPlan() (requests, warmup int) {
	requests, warmup = defaultTTFBRequests, defaultTTFBWarmup
	if t.rule.Requests != nil {
		requests = *t.rule.Requests
	}
	if t.rule.Warmup != nil {
		warmup = *t.rule.Warmup
	}
	return requests, warmup
}

// TTFBPercentile is the percentile the rule judges.
func (t PageTarget) TTFBPercentile() int {
	if t.rule.Percentile != nil {
		return *t.rule.Percentile
	}
	return defaultTTFBPercentile
}

// Percentile is the nearest-rank percentile of the samples.
func Percentile(samples []time.Duration, p int) time.Duration {
	if len(samples) == 0 {
		return 0
	}
	sorted := slices.Clone(samples)
	slices.Sort(sorted)
	rank := (p*len(sorted) + 99) / 100
	return sorted[max(rank, 1)-1]
}

// CheckTTFB judges the percentile of the samples against max-ttfb.
func (t PageTarget) CheckTTFB(samples []time.Duration) []vo.CheckFinding {
	if len(samples) == 0 || t.rule.MaxTTFB == nil {
		return nil
	}
	p := t.TTFBPercentile()
	got := Percentile(samples, p)
	if got <= *t.rule.MaxTTFB {
		return nil
	}
	return []vo.CheckFinding{t.rule.finding(t.URL, "TTFB p%d %s over %d requests, at most %s", p, shortDuration(got), len(samples), shortDuration(*t.rule.MaxTTFB))}
}

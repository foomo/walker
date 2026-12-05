package sitecheck

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func steps(n int) []time.Duration {
	out := make([]time.Duration, n)
	for i := range out {
		out[i] = time.Duration(i+1) * 10 * time.Millisecond
	}
	return out
}

func TestCheckTTFB(t *testing.T) {
	rule := targetOf(t, "ttfb", "    max-ttfb: 100ms\n")
	assert.Equal(t, []string{"TTFB p75 150ms over 20 requests, at most 100ms"}, messages(rule.CheckTTFB(steps(20))))

	pass := targetOf(t, "ttfb", "    max-ttfb: 150ms\n")
	assert.Empty(t, pass.CheckTTFB(steps(20)))

	p100 := targetOf(t, "ttfb", "    max-ttfb: 190ms\n    percentile: 100\n")
	assert.Equal(t, []string{"TTFB p100 200ms over 20 requests, at most 190ms"}, messages(p100.CheckTTFB(steps(20))))

	one := targetOf(t, "ttfb", "    max-ttfb: 5ms\n    requests: 5\n")
	assert.Equal(t, []string{"TTFB p75 10ms over 1 requests, at most 5ms"}, messages(one.CheckTTFB(steps(1))))
}

func TestCheckTTFB_UnsortedSamples(t *testing.T) {
	rule := targetOf(t, "ttfb", "    max-ttfb: 100ms\n")
	samples := steps(20)
	samples[0], samples[19] = samples[19], samples[0]
	assert.Equal(t, []string{"TTFB p75 150ms over 20 requests, at most 100ms"}, messages(rule.CheckTTFB(samples)))
}

func TestTTFBPlan(t *testing.T) {
	requests, warmup := targetOf(t, "ttfb", "    max-ttfb: 1s\n").TTFBPlan()
	assert.Equal(t, 20, requests)
	assert.Equal(t, 1, warmup)

	requests, warmup = targetOf(t, "ttfb", "    max-ttfb: 1s\n    requests: 7\n    warmup: 0\n").TTFBPlan()
	assert.Equal(t, 7, requests)
	assert.Equal(t, 0, warmup)
}

func TestPercentileIsExact(t *testing.T) {
	ms := func(n int) []time.Duration {
		out := make([]time.Duration, n)
		for i := range out {
			out[i] = time.Duration(i+1) * time.Millisecond
		}
		return out
	}
	assert.Equal(t, 7*time.Millisecond, Percentile(ms(25), 28), "ceil(0.28*25) is 7, in floating point 7.000000000000001")
	assert.Equal(t, 28*time.Millisecond, Percentile(ms(50), 56))
	assert.Equal(t, 15*time.Millisecond, Percentile(ms(20), 75))
	assert.Equal(t, time.Millisecond, Percentile(ms(20), 1))
	assert.Equal(t, 20*time.Millisecond, Percentile(ms(20), 100))
}

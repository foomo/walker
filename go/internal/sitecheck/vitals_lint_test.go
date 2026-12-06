package sitecheck

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadOneRule(body string) (*Rules, error) {
	return Load([]byte("rules:\n  - id: r\n" + body))
}

func TestWebVitalsLint(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"sample and lcp", "    type: web-vitals\n    sample: 1\n    max-lcp: 2.5s\n", ""},
		{"when url, score, desktop, runs", "    type: web-vitals\n    when: {url: /}\n    min-score: 90\n    form-factor: desktop\n    runs: 3\n", ""},
		{"no selection", "    type: web-vitals\n    max-lcp: 2.5s\n", "sample or when.url"},
		{"no budget", "    type: web-vitals\n    sample: 1\n", "needs a budget"},
		{"form factor", "    type: web-vitals\n    sample: 1\n    max-lcp: 2s\n    form-factor: tablet\n", "form-factor"},
		{"runs zero", "    type: web-vitals\n    sample: 1\n    max-lcp: 2s\n    runs: 0\n", "runs"},
		{"runs negative", "    type: web-vitals\n    sample: 1\n    max-lcp: 2s\n    runs: -1\n", "runs"},
		{"bad duration", "    type: web-vitals\n    sample: 1\n    max-lcp: fast\n", "line 5"},
		{"score above 100", "    type: web-vitals\n    sample: 1\n    min-score: 101\n", "min-score"},
		{"worst below median budget", "    type: web-vitals\n    sample: 1\n    max-lcp: 3s\n    max-lcp-worst: 2s\n", "max-lcp-worst"},
		{"task below lighthouse floor", "    type: web-vitals\n    sample: 1\n    max-task: 30ms\n", "max-task"},
		{"bad lcp-element regex", "    type: web-vitals\n    sample: 1\n    lcp-element: {forbid: [\"(\"]}\n", "regex"},
		{"bad forbid-shift regex", "    type: web-vitals\n    sample: 1\n    forbid-shift: [\"[\"]\n", "regex"},
		{"bad group-by regex", "    type: web-vitals\n    sample: 1\n    max-lcp: 2s\n    group-by: \"(\"\n", "regex"},
		{"origins are a budget", "    type: web-vitals\n    sample: 1\n    allow-origins: [www.example.com]\n", ""},
		{"duplicates are a budget", "    type: web-vitals\n    sample: 1\n    max-duplicate-downloads: 0\n", ""},
		{"preloaded lcp is a budget", "    type: web-vitals\n    sample: 1\n    lcp-element: {preloaded: true}\n", ""},
		{"empty origin", "    type: web-vitals\n    sample: 1\n    allow-origins: [\"\"]\n", "allow-origins"},
		{"negative duplicates", "    type: web-vitals\n    sample: 1\n    max-duplicate-downloads: -1\n", "max-duplicate-downloads"},
		{"origins on another rule", "    type: status\n    expect: \"200\"\n    allow-origins: [x.com]\n", "only for web-vitals"},
		{"web-vitals key on another rule", "    type: status\n    expect: \"200\"\n    runs: 3\n", "only for web-vitals"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := loadOneRule(c.body)
			if c.want == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), c.want)
		})
	}

	r, err := loadOneRule("    type: web-vitals\n    sample: 1\n    max-lcp: 2.5s\n    max-task: 150ms\n    lcp-element: {allow-tags: img, forbid: [consent]}\n")
	require.NoError(t, err)
	rule := r.List[0]
	assert.Equal(t, 2500*time.Millisecond, *rule.MaxLCP)
	assert.Equal(t, 150*time.Millisecond, *rule.MaxTask)
	assert.Equal(t, StringList{"img"}, rule.LCPElement.AllowTags)
	assert.Len(t, rule.lcpForbidRe, 1)
}

func TestTTFBLint(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"valid", "    type: ttfb\n    sample: 2\n    max-ttfb: 800ms\n", ""},
		{"all keys", "    type: ttfb\n    when: {url: /p/}\n    max-ttfb: 1s\n    percentile: 90\n    requests: 5\n    warmup: 0\n", ""},
		{"no budget", "    type: ttfb\n    sample: 2\n", "max-ttfb"},
		{"percentile zero", "    type: ttfb\n    sample: 2\n    max-ttfb: 1s\n    percentile: 0\n", "percentile"},
		{"percentile 101", "    type: ttfb\n    sample: 2\n    max-ttfb: 1s\n    percentile: 101\n", "percentile"},
		{"requests 4", "    type: ttfb\n    sample: 2\n    max-ttfb: 1s\n    requests: 4\n", "requests"},
		{"warmup negative", "    type: ttfb\n    sample: 2\n    max-ttfb: 1s\n    warmup: -1\n", "warmup"},
		{"no selection", "    type: ttfb\n    max-ttfb: 1s\n", "sample or when.url"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := loadOneRule(c.body)
			if c.want == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), c.want)
		})
	}

	r, err := loadOneRule("    type: ttfb\n    sample: 2\n    max-ttfb: 800ms\n")
	require.NoError(t, err)
	rule := r.List[0]
	assert.Equal(t, 800*time.Millisecond, *rule.MaxTTFB)
	assert.Nil(t, rule.Percentile)
	assert.Nil(t, rule.Requests)
	assert.Nil(t, rule.Warmup)
}

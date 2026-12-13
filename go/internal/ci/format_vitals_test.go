package ci

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func vitalsRun(withVitals bool) Run {
	measured := PageResult{URL: "https://x/", Status: 200, State: StateChecked, Ran: []string{"home-vitals"}}
	if withVitals {
		measured.Vitals = &vo.WebVitals{
			FormFactor: "mobile", Runs: 3, LighthouseVersion: "12.3.0",
			LCP: 1900 * time.Millisecond, FCP: 1200 * time.Millisecond, TBT: 120 * time.Millisecond, LongestTask: 212 * time.Millisecond,
			CLS: 0.02, Score: 91,
			LCPElement: vo.VitalsElement{Tag: "img", Selector: "main > img", Snippet: "<img>"},
			TTFB:       120 * time.Millisecond, TTFBPercentile: 75, TTFBRequests: 20,
		}
	}
	other := PageResult{URL: "https://x/b", Status: 200, State: StateChecked}
	return Run{Results: []PageResult{measured, other}, Rules: nil}
}

func TestTextShowsVitalsOfMeasuredPagesOnly(t *testing.T) {
	out := render(t, FormatText, vitalsRun(true))
	lighthouse := "vitals: LCP 1.9s, FCP 1.2s, TBT 120ms, CLS 0.02, score 91 (mobile, median of 3)"
	ttfb := "vitals: TTFB p75 120ms over 20 requests"
	assert.Contains(t, out, lighthouse)
	assert.Contains(t, out, ttfb)
	assert.Equal(t, 2, strings.Count(out, "vitals:"))
	assert.Greater(t, strings.Index(out, lighthouse), strings.Index(out, "home-vitals"), "after the passed check of the page")
	assert.Less(t, strings.Index(out, lighthouse), strings.Index(out, "https://x/b"), "inside the block of its page")
}

func TestTextLeavesZeroPartsOut(t *testing.T) {
	run := vitalsRun(false)
	run.Results[0].Vitals = &vo.WebVitals{FormFactor: "desktop", Runs: 1, LCP: 2500 * time.Millisecond, Score: 88.4}
	out := render(t, FormatText, run)
	assert.Contains(t, out, "vitals: LCP 2.5s, score 88.4 (desktop)")
	assert.NotContains(t, out, "TTFB")
}

func TestJSONHasVitalsOnMeasuredPagesOnly(t *testing.T) {
	var doc struct {
		Pages []map[string]any `json:"pages"`
	}
	require.NoError(t, json.Unmarshal([]byte(render(t, FormatJSON, vitalsRun(true))), &doc))
	require.Len(t, doc.Pages, 2)
	vitals, ok := doc.Pages[0]["vitals"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, map[string]any{
		"formFactor": "mobile", "runs": float64(3), "lighthouseVersion": "12.3.0",
		"lcpMs": float64(1900), "fcpMs": float64(1200), "tbtMs": float64(120), "longestTaskMs": float64(212), "ttfbMs": float64(120),
		"cls": 0.02, "score": float64(91),
		"lcpElement":     map[string]any{"tag": "img", "selector": "main > img", "snippet": "<img>"},
		"ttfbPercentile": float64(75), "ttfbRequests": float64(20),
	}, vitals)
	assert.NotContains(t, doc.Pages[1], "vitals")
}

func TestOtherFormatsIgnoreVitals(t *testing.T) {
	for _, format := range []string{"junit", "github"} {
		assert.Equal(t, render(t, formats[Format(format)], vitalsRun(false)), render(t, formats[Format(format)], vitalsRun(true)), format)
	}
}

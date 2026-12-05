package ci

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/foomo/walker/go/internal/vo"
)

type jsonVitals struct {
	FormFactor        string       `json:"formFactor,omitempty"`
	Runs              int          `json:"runs,omitempty"`
	LighthouseVersion string       `json:"lighthouseVersion,omitempty"`
	LCPMs             float64      `json:"lcpMs,omitempty"`
	FCPMs             float64      `json:"fcpMs,omitempty"`
	TBTMs             float64      `json:"tbtMs,omitempty"`
	LongestTaskMs     float64      `json:"longestTaskMs,omitempty"`
	TTFBMs            float64      `json:"ttfbMs,omitempty"`
	CLS               float64      `json:"cls,omitempty"`
	Score             float64      `json:"score,omitempty"`
	LCPElement        *jsonElement `json:"lcpElement,omitempty"`
	TTFBPercentile    int          `json:"ttfbPercentile,omitempty"`
	TTFBRequests      int          `json:"ttfbRequests,omitempty"`
}

type jsonElement struct {
	Tag      string `json:"tag,omitempty"`
	Selector string `json:"selector,omitempty"`
	Snippet  string `json:"snippet,omitempty"`
}

func milliseconds(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

func jsonVitalsOf(v *vo.WebVitals) *jsonVitals {
	if v == nil {
		return nil
	}
	out := &jsonVitals{
		FormFactor: v.FormFactor, Runs: v.Runs, LighthouseVersion: v.LighthouseVersion,
		LCPMs: milliseconds(v.LCP), FCPMs: milliseconds(v.FCP), TBTMs: milliseconds(v.TBT),
		LongestTaskMs: milliseconds(v.LongestTask), TTFBMs: milliseconds(v.TTFB),
		CLS: v.CLS, Score: v.Score, TTFBPercentile: v.TTFBPercentile, TTFBRequests: v.TTFBRequests,
	}
	if v.LCPElement != (vo.VitalsElement{}) {
		out.LCPElement = &jsonElement{Tag: v.LCPElement.Tag, Selector: v.LCPElement.Selector, Snippet: v.LCPElement.Snippet}
	}
	return out
}

func trimFloat(v float64, decimals int) string {
	s := strconv.FormatFloat(v, 'f', decimals, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

func shortDuration(d time.Duration) string { return d.Round(time.Millisecond).String() }

// vitalsLines are the text report lines of a measured page: one for the
// Lighthouse run, one for the ttfb rule, parts that are zero left out.
func vitalsLines(v *vo.WebVitals) (lines []string) {
	if v == nil {
		return nil
	}
	if v.FormFactor != "" {
		var parts []string
		if v.LCP > 0 {
			parts = append(parts, "LCP "+shortDuration(v.LCP))
		}
		if v.FCP > 0 {
			parts = append(parts, "FCP "+shortDuration(v.FCP))
		}
		if v.TBT > 0 {
			parts = append(parts, "TBT "+shortDuration(v.TBT))
		}
		if v.CLS > 0 {
			parts = append(parts, "CLS "+trimFloat(v.CLS, 3))
		}
		if v.Score > 0 {
			parts = append(parts, "score "+trimFloat(v.Score, 1))
		}
		how := v.FormFactor
		if v.Runs > 1 {
			how += fmt.Sprintf(", median of %d", v.Runs)
		}
		lines = append(lines, fmt.Sprintf("vitals: %s (%s)", strings.Join(parts, ", "), how))
	}
	if v.TTFBRequests > 0 {
		lines = append(lines, fmt.Sprintf("vitals: TTFB p%d %s over %d requests", v.TTFBPercentile, shortDuration(v.TTFB), v.TTFBRequests))
	}
	return lines
}

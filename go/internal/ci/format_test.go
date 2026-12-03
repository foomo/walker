package ci

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, got, 0o644))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))
}

func sampleReport() *semanticshape.Report {
	return &semanticshape.Report{
		Group:   "product",
		Shape:   "groups/product.semanticshape.html",
		Penalty: 5,
		Score:   &semanticshape.ScoreNode{Path: "/", Points: 8, Max: 10},
		Findings: []*semanticshape.Finding{{
			Severity: semanticshape.SeverityError,
			Penalty:  5,
			Rule:     "min-length",
			Path:     "/head/title",
			Locator:  "html > head > title",
			Message:  "too short",
			Source:   "groups/product.semanticshape.html:12",
		}},
	}
}

func sampleRun() Run {
	return Run{
		Policy:    Policy{FailOn: "error"},
		ShapeRoot: "shapes",
		Results: []PageResult{
			{URL: "https://shop/product/1", Status: 200, Group: "product", State: StateValidated, Report: sampleReport()},
			{URL: "https://shop/static/app.css", Status: 200, State: StateSkipped, Reason: "not html"},
			{URL: "https://shop/gone", Status: 404, State: StateError, Reason: "the page returned 404 Not Found"},
		},
	}
}

func TestFormatText(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, FormatText(&buf, sampleRun()))
	out := buf.String()
	assert.Contains(t, out, "https://shop/product/1\n")
	assert.Contains(t, out, "  • score 80% (8/10)\n")
	assert.Contains(t, out, "  • ❌ min-length: too short (groups/product.semanticshape.html:12)\n")
	assert.Contains(t, out, "  • ❌ failed: 1 error findings\n")
	assert.Contains(t, out, "  • ⏭️ skipped: not html\n")
	assert.Contains(t, out, "  • ❌ error: the page returned 404 Not Found\n")
	assert.Contains(t, out, "Pages:     2 failed, 1 skipped, 3 total\n")
	assert.NotContains(t, out, "truncated")
	golden(t, "text.golden", buf.Bytes())
}

func TestFormatTextTruncated(t *testing.T) {
	run := sampleRun()
	run.Truncated = true
	var buf bytes.Buffer
	require.NoError(t, FormatText(&buf, run))
	assert.Contains(t, buf.String(), "crawl truncated: max pages reached\n")
}

type jsonRun struct {
	Truncated bool   `json:"truncated"`
	ShapeRoot string `json:"shapeRoot"`
	Summary   struct {
		Pages, Validated, Skipped, Errors, Failed int
	} `json:"summary"`
	Pages []struct {
		URL     string   `json:"url"`
		Status  int      `json:"status"`
		Group   string   `json:"group"`
		Shape   string   `json:"shape"`
		State   string   `json:"state"`
		Reason  string   `json:"reason"`
		Failed  bool     `json:"failed"`
		Reasons []string `json:"reasons"`
		Score   *struct {
			Points  int     `json:"points"`
			Max     int     `json:"max"`
			Percent float64 `json:"percent"`
		} `json:"score"`
		Penalty  int `json:"penalty"`
		Findings []struct {
			Severity string `json:"severity"`
			Rule     string `json:"rule"`
			Path     string `json:"path"`
			Message  string `json:"message"`
			Locator  string `json:"locator"`
			Source   string `json:"source"`
			Penalty  int    `json:"penalty"`
		} `json:"findings"`
	} `json:"pages"`
}

func TestFormatJSON(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, FormatJSON(&buf, sampleRun()))
	var got jsonRun
	require.NoError(t, json.Unmarshal(buf.Bytes(), &got))

	assert.False(t, got.Truncated)
	assert.Equal(t, "shapes", got.ShapeRoot)
	assert.Equal(t, 3, got.Summary.Pages)
	assert.Equal(t, 1, got.Summary.Failed)
	require.Len(t, got.Pages, 3)

	p := got.Pages[0]
	assert.Equal(t, "https://shop/product/1", p.URL)
	assert.Equal(t, "validated", p.State)
	assert.True(t, p.Failed)
	assert.Equal(t, []string{"1 error findings"}, p.Reasons)
	assert.Equal(t, "groups/product.semanticshape.html", p.Shape)
	require.NotNil(t, p.Score)
	assert.Equal(t, 80.0, p.Score.Percent)
	assert.Equal(t, 5, p.Penalty)
	require.Len(t, p.Findings, 1)
	assert.Equal(t, "groups/product.semanticshape.html:12", p.Findings[0].Source)
	assert.Equal(t, "error", p.Findings[0].Severity)

	assert.Equal(t, "skipped", got.Pages[1].State)
	assert.Nil(t, got.Pages[1].Score)
	assert.NotNil(t, got.Pages[1].Findings)
	assert.Empty(t, got.Pages[1].Findings)
	assert.Equal(t, "error", got.Pages[2].State)
	assert.Equal(t, "the page returned 404 Not Found", got.Pages[2].Reason)

	assert.Contains(t, buf.String(), `"locator": "html > head > title"`)

	golden(t, "json.golden", buf.Bytes())
}

func TestFormatJSONTruncated(t *testing.T) {
	run := sampleRun()
	run.Truncated = true
	var buf bytes.Buffer
	require.NoError(t, FormatJSON(&buf, run))
	var got jsonRun
	require.NoError(t, json.Unmarshal(buf.Bytes(), &got))
	assert.True(t, got.Truncated)
}

func TestFormatTextNothingValidated(t *testing.T) {
	run := Run{Results: []PageResult{{URL: "https://x/", State: StateSkipped, Reason: "not html"}}}
	var buf bytes.Buffer
	require.NoError(t, FormatText(&buf, run))
	assert.Contains(t, buf.String(), "no page was validated\n")
}

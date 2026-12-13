package ci

import (
	"bytes"
	"testing"

	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func taggedShapeRun() Run {
	report := &semanticshape.Report{Group: "g", Shape: "/default", Findings: []*semanticshape.Finding{
		{Severity: semanticshape.SeverityError, Rule: "occurrence", Path: "html/body/val:selector(img:not([alt]))", Message: "got 1, expected exactly 0", Source: "default.semanticshape.html:3", Tags: []string{"Req-62.1", "req-10"}},
	}}
	return Run{Results: []PageResult{{URL: "https://x/p", State: StateValidated, Report: report}}}
}

func TestShapeTagsAreInEveryFormat(t *testing.T) {
	for _, format := range []string{"text", "json", "junit", "github"} {
		t.Run(format, func(t *testing.T) {
			var buf bytes.Buffer
			require.NoError(t, formats[Format(format)](&buf, taggedShapeRun()))
			assert.Contains(t, buf.String(), "Req-62.1")
		})
	}
}

func TestCheckSourceIsInEveryFormat(t *testing.T) {
	run := Run{Results: []PageResult{{
		URL: "https://x/p/1", State: StateChecked, Ran: []string{"image-status"},
		Checks: []vo.CheckFinding{{Rule: "image-status", Tags: []string{"Req-64.7"}, Level: vo.ValidationLevelError, URL: "https://x/image/a", Source: "https://x/p/1", Message: "status 404, want 200"}},
	}}, Rules: []sitecheck.RuleInfo{{ID: "image-status", Tags: []string{"Req-64.7"}, Type: "subresource"}}}
	for _, format := range []string{"text", "json", "junit", "github"} {
		t.Run(format, func(t *testing.T) {
			var buf bytes.Buffer
			require.NoError(t, formats[Format(format)](&buf, run))
			assert.Contains(t, buf.String(), "https://x/image/a")
			assert.Contains(t, buf.String(), "https://x/p/1")
		})
	}
	var buf bytes.Buffer
	require.NoError(t, FormatText(&buf, run))
	assert.Contains(t, buf.String(), "(https://x/image/a, on https://x/p/1)")
}

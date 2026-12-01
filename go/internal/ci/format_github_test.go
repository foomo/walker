package ci

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func githubLines(t *testing.T, run Run) []string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, FormatGitHub(&buf, run))
	out := strings.TrimSuffix(buf.String(), "\n")
	if out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

func finding(sev semanticshape.Severity, rule, message, source string) *semanticshape.Finding {
	return &semanticshape.Finding{Severity: sev, Rule: rule, Message: message, Source: source}
}

func pageWith(url string, findings ...*semanticshape.Finding) PageResult {
	rep := report(10, 10)
	rep.Findings = findings
	return PageResult{URL: url, State: StateValidated, Report: rep}
}

func TestFormatGitHub(t *testing.T) {
	assert.Equal(t, []string{
		"::error file=shapes/groups/product.semanticshape.html,line=12,title=min-length::https://shop/product/1: too short",
		"::error::https://shop/gone: the page returned 404 Not Found",
	}, githubLines(t, sampleRun()))
}

func TestFormatGitHubSeverities(t *testing.T) {
	run := Run{ShapeRoot: "shapes", Results: []PageResult{pageWith("https://x/",
		finding(semanticshape.SeverityWarn, "r1", "w", "a.semanticshape.html:3"),
		finding(semanticshape.SeverityInfo, "r2", "i", "a.semanticshape.html:4"),
	)}}
	assert.Equal(t, []string{
		"::warning file=shapes/a.semanticshape.html,line=3,title=r1::https://x/: w",
		"::notice file=shapes/a.semanticshape.html,line=4,title=r2::https://x/: i",
	}, githubLines(t, run))
}

func TestFormatGitHubCollapses(t *testing.T) {
	run := Run{ShapeRoot: "shapes"}
	for i := 0; i < 300; i++ {
		run.Results = append(run.Results, pageWith(fmt.Sprintf("https://shop/p/%d", i),
			finding(semanticshape.SeverityError, "min-length", "too short", "default.semanticshape.html:5")))
	}
	lines := githubLines(t, run)
	require.Len(t, lines, 1)
	assert.True(t, strings.HasSuffix(lines[0], "too short (300 pages, first: https://shop/p/0)"), lines[0])
}

func TestFormatGitHubKeepsDifferentFindingsApart(t *testing.T) {
	run := Run{Results: []PageResult{
		pageWith("https://x/1", finding(semanticshape.SeverityError, "r", "one", "a:1")),
		pageWith("https://x/2", finding(semanticshape.SeverityError, "r", "two", "a:1")),
	}}
	assert.Len(t, githubLines(t, run), 2)
}

func TestFormatGitHubEscapes(t *testing.T) {
	run := Run{Results: []PageResult{pageWith("https://x/",
		finding(semanticshape.SeverityError, "a:b,c", "100%\nline2\r", "s.semanticshape.html:1"))}}
	lines := githubLines(t, run)
	require.Len(t, lines, 1)
	assert.Equal(t, "::error file=s.semanticshape.html,line=1,title=a%3Ab%2Cc::https://x/: 100%25%0Aline2%0D", lines[0])
}

func TestFormatGitHubSources(t *testing.T) {
	run := Run{ShapeRoot: "shapes", Results: []PageResult{pageWith("https://x/",
		finding(semanticshape.SeverityError, "r", "no line", "default.semanticshape.html"),
		finding(semanticshape.SeverityError, "r", "no source", ""),
	)}}
	assert.Equal(t, []string{
		"::error file=shapes/default.semanticshape.html,title=r::https://x/: no line",
		"::error title=r::https://x/: no source",
	}, githubLines(t, run))
}

func TestFormatGitHubAbsoluteShapeRoot(t *testing.T) {
	wd, err := os.Getwd()
	require.NoError(t, err)
	run := Run{ShapeRoot: filepath.Join(wd, "shapes"), Results: []PageResult{pageWith("https://x/",
		finding(semanticshape.SeverityError, "r", "m", "a.semanticshape.html:2"))}}
	assert.Equal(t, []string{"::error file=shapes/a.semanticshape.html,line=2,title=r::https://x/: m"}, githubLines(t, run))
}

func TestFormatGitHubSkippedPageHasNoAnnotation(t *testing.T) {
	run := Run{Results: []PageResult{{URL: "https://x/a.css", State: StateSkipped, Reason: "not html"}}}
	assert.Equal(t, []string{"::error::no page was validated"}, githubLines(t, run))
}

func TestFormatGitHubRunProblemsComeFirst(t *testing.T) {
	run := sampleRun()
	run.Truncated = true
	lines := githubLines(t, run)
	require.NotEmpty(t, lines)
	assert.Equal(t, "::error::crawl truncated: max pages reached", lines[0])
	assert.Len(t, lines, 3)
}

func TestFormatGitHubCollapsesPageErrors(t *testing.T) {
	run := Run{}
	for i := 0; i < 300; i++ {
		run.Results = append(run.Results, PageResult{URL: fmt.Sprintf("https://shop/p/%d", i), State: StateError,
			Reason: `no shape for group "blog" and no default`})
	}
	run.Results = append(run.Results, PageResult{URL: "https://shop/down", State: StateError, Reason: "HTTP 500"})
	lines := githubLines(t, run)
	assert.Equal(t, []string{
		`::error::no page was validated`,
		`::error::no shape for group "blog" and no default (300 pages, first: https://shop/p/0)`,
		`::error::https://shop/down: HTTP 500`,
	}, lines)
}

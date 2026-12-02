package ci

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"strings"
	"testing"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const hstsMessage = "Strict-Transport-Security: 2 header lines, want 1"

func checksRun() Run {
	hsts := func(url string) vo.CheckFinding {
		return vo.CheckFinding{Rule: "hsts", Tags: []string{"AC-01.1"}, Level: vo.ValidationLevelError, URL: url, Message: hstsMessage}
	}
	return Run{
		Rules: []sitecheck.RuleInfo{{ID: "hsts", Tags: []string{"AC-01.1"}, Type: "header"}, {ID: "mixed", Type: "subresource-scheme"}},
		Results: []PageResult{
			{URL: "https://x/", Status: 200, Group: "default", State: StateChecked, Checks: []vo.CheckFinding{hsts("https://x/")}},
			{URL: "https://x/sitemap.xml", Status: 200, State: StateChecked, Probe: true, Checks: []vo.CheckFinding{hsts("https://x/sitemap.xml")}},
			{URL: "https://x/other", Status: 200, Group: "default", State: StateChecked, Checks: []vo.CheckFinding{
				{Rule: "mixed", Level: vo.ValidationLevelWarning, URL: "https://x/other", Message: "img src=http://i/a.jpg uses http"},
			}},
		},
	}
}

func render(t *testing.T, f Formatter, run Run) string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, f(&buf, run))
	return buf.String()
}

func TestFormatTextListsCheckFindings(t *testing.T) {
	out := render(t, FormatText, checksRun())
	assert.Contains(t, out, "check error hsts [AC-01.1]: "+hstsMessage+" (https://x/)")
	assert.Contains(t, out, "check warning mixed: img src=http://i/a.jpg uses http (https://x/other)")
	assert.Contains(t, out, "failed: 1 check errors")
	assert.Contains(t, out, "pages 3, validated 0, checked 3, skipped 0, errors 0, failed 2")
}

func TestFormatJSONHasCheckFindings(t *testing.T) {
	var doc struct {
		Summary struct {
			Checked int `json:"checked"`
			Failed  int `json:"failed"`
		} `json:"summary"`
		Rules []struct {
			ID   string
			Tags []string
			Type string
		} `json:"rules"`
		Pages []struct {
			URL    string `json:"url"`
			Probe  bool   `json:"probe"`
			Failed bool   `json:"failed"`
			Checks []struct {
				Level, Rule, URL, Message string
				Tags                      []string
			} `json:"checks"`
		} `json:"pages"`
	}
	require.NoError(t, json.Unmarshal([]byte(render(t, FormatJSON, checksRun())), &doc))
	assert.Equal(t, 3, doc.Summary.Checked)
	assert.Equal(t, 2, doc.Summary.Failed)
	require.Len(t, doc.Rules, 2)
	assert.Equal(t, []string{"AC-01.1"}, doc.Rules[0].Tags)
	require.Len(t, doc.Pages, 3)
	assert.True(t, doc.Pages[1].Probe)
	assert.True(t, doc.Pages[0].Failed)
	assert.False(t, doc.Pages[2].Failed, "a warning does not break the error policy")
	require.Len(t, doc.Pages[0].Checks, 1)
	assert.Equal(t, "hsts", doc.Pages[0].Checks[0].Rule)
	assert.Equal(t, "error", doc.Pages[0].Checks[0].Level)
	assert.Equal(t, hstsMessage, doc.Pages[0].Checks[0].Message)
}

func TestFormatJSONWithoutChecksHasNoCheckKeys(t *testing.T) {
	out := render(t, FormatJSON, Run{Results: []PageResult{validated(report(10, 10))}})
	for _, key := range []string{`"checks"`, `"rules"`, `"probe"`, `"checked"`} {
		assert.NotContains(t, out, key)
	}
}

func TestFormatJUnitHasOneCasePerRule(t *testing.T) {
	type testcase struct {
		Classname string `xml:"classname,attr"`
		Name      string `xml:"name,attr"`
		Failure   *struct {
			Message string `xml:"message,attr"`
			Text    string `xml:",chardata"`
		} `xml:"failure"`
	}
	var doc struct {
		Suites []struct {
			Name  string     `xml:"name,attr"`
			Cases []testcase `xml:"testcase"`
		} `xml:"testsuite"`
	}
	out := render(t, FormatJUnit, checksRun())
	require.NoError(t, xml.Unmarshal([]byte(out), &doc), out)
	require.Len(t, doc.Suites, 2)
	assert.Equal(t, "walker-checks", doc.Suites[1].Name)
	cases := doc.Suites[1].Cases
	require.Len(t, cases, 2)
	assert.Equal(t, "hsts [AC-01.1]", cases[0].Name)
	require.NotNil(t, cases[0].Failure)
	assert.Equal(t, "2 findings on 2 pages", cases[0].Failure.Message)
	assert.Contains(t, cases[0].Failure.Text, "https://x/sitemap.xml: "+hstsMessage)
	assert.Equal(t, "mixed", cases[1].Name)
	assert.Nil(t, cases[1].Failure, "a warning does not break the error policy")
}

func TestFormatJUnitWithoutRulesKeepsTheSingleSuite(t *testing.T) {
	out := render(t, FormatJUnit, Run{Results: []PageResult{validated(report(10, 10))}})
	assert.True(t, strings.HasPrefix(strings.TrimPrefix(out, xml.Header), "<testsuite "), out)
}

func TestFormatGitHubAnnotatesCheckFindings(t *testing.T) {
	out := render(t, FormatGitHub, checksRun())
	assert.Contains(t, out, "::error title=hsts [AC-01.1]::"+hstsMessage+" (2 pages, first: https://x/)")
	assert.Contains(t, out, "::warning title=mixed::https://x/other: img src=http://i/a.jpg uses http")
}

func manyTagsRun() Run {
	return Run{
		Rules: []sitecheck.RuleInfo{{ID: "hsts", Tags: []string{"AC-01.1", "security"}, Type: "header"}, {ID: "plain", Type: "status"}},
		Results: []PageResult{{
			URL: "https://x/", State: StateChecked, Ran: []string{"hsts", "plain"},
			Checks: []vo.CheckFinding{{Rule: "hsts", Tags: []string{"AC-01.1", "security"}, Level: vo.ValidationLevelError, URL: "https://x/", Message: "m"}},
		}},
	}
}

func TestSeveralTagsAreOneBracket(t *testing.T) {
	text := render(t, FormatText, manyTagsRun())
	assert.Contains(t, text, "check error hsts [AC-01.1, security]: m (https://x/)")
	assert.Contains(t, text, "check ok plain\n", "a rule without tags has no brackets")

	junit := render(t, FormatJUnit, manyTagsRun())
	assert.Contains(t, junit, `name="hsts [AC-01.1, security]"`)
	assert.Contains(t, junit, `name="plain"`)

	gh := render(t, FormatGitHub, manyTagsRun())
	assert.Contains(t, gh, "::error title=hsts [AC-01.1%2C security]::")

	var doc struct {
		Rules []struct {
			ID   string
			Tags []string
		}
		Pages []struct{ Checks []struct{ Tags []string } }
	}
	require.NoError(t, json.Unmarshal([]byte(render(t, FormatJSON, manyTagsRun())), &doc))
	assert.Equal(t, []string{"AC-01.1", "security"}, doc.Rules[0].Tags)
	assert.Equal(t, []string{"AC-01.1", "security"}, doc.Pages[0].Checks[0].Tags)
}

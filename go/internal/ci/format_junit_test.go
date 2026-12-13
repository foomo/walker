package ci

import (
	"bytes"
	"encoding/xml"
	"testing"

	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type parsedSuite struct {
	XMLName  xml.Name `xml:"testsuite"`
	Name     string   `xml:"name,attr"`
	Tests    int      `xml:"tests,attr"`
	Failures int      `xml:"failures,attr"`
	Errors   int      `xml:"errors,attr"`
	Skipped  int      `xml:"skipped,attr"`
	Cases    []struct {
		Classname string `xml:"classname,attr"`
		Name      string `xml:"name,attr"`
		Failure   *struct {
			Message string `xml:"message,attr"`
			Text    string `xml:",chardata"`
		} `xml:"failure"`
		Error *struct {
			Message string `xml:"message,attr"`
		} `xml:"error"`
		Skipped *struct {
			Message string `xml:"message,attr"`
		} `xml:"skipped"`
	} `xml:"testcase"`
}

func TestFormatsRegistered(t *testing.T) {
	for _, name := range []string{"text", "json", "junit", "github"} {
		assert.Contains(t, FormatNames(), name)
	}
}

func TestFormatJUnit(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, FormatJUnit(&buf, sampleRun()))
	var suite parsedSuite
	require.NoError(t, xml.Unmarshal(buf.Bytes(), &suite))

	assert.Equal(t, "walker-shapes", suite.Name)
	assert.Equal(t, 3, suite.Tests)
	assert.Equal(t, 1, suite.Failures)
	assert.Equal(t, 1, suite.Errors)
	assert.Equal(t, 1, suite.Skipped)
	require.Len(t, suite.Cases, 3)

	failed := suite.Cases[0]
	assert.Equal(t, "product", failed.Classname)
	assert.Equal(t, "https://shop/product/1", failed.Name)
	require.NotNil(t, failed.Failure)
	assert.Equal(t, "1 error findings", failed.Failure.Message)
	assert.Contains(t, failed.Failure.Text, "error min-length /head/title: too short (groups/product.semanticshape.html:12)")

	require.NotNil(t, suite.Cases[1].Skipped)
	assert.Equal(t, "not html", suite.Cases[1].Skipped.Message)
	require.NotNil(t, suite.Cases[2].Error)
	assert.Equal(t, "the page returned 404 Not Found", suite.Cases[2].Error.Message)

	golden(t, "junit.golden", buf.Bytes())
}

func TestFormatJUnitPassingPage(t *testing.T) {
	run := Run{Policy: Policy{FailOn: "error"}, Results: []PageResult{validated(report(10, 10))}}
	var buf bytes.Buffer
	require.NoError(t, FormatJUnit(&buf, run))
	var suite parsedSuite
	require.NoError(t, xml.Unmarshal(buf.Bytes(), &suite))
	require.Len(t, suite.Cases, 1)
	assert.Nil(t, suite.Cases[0].Failure)
	assert.Nil(t, suite.Cases[0].Error)
	assert.Nil(t, suite.Cases[0].Skipped)
}

func TestFormatJUnitEscapes(t *testing.T) {
	rep := report(10, 10)
	rep.Findings = []*semanticshape.Finding{{
		Severity: semanticshape.SeverityError,
		Rule:     "occurrence",
		Path:     "/a",
		Message:  "bad <a href=\"x\">&</a>\nsecond line",
		Source:   "s.semanticshape.html:1",
	}}
	run := Run{
		Policy:  Policy{FailOn: "error"},
		Results: []PageResult{{URL: "https://x/?a=1&b=<2>", State: StateValidated, Group: "g<&>", Report: rep}},
	}
	var buf bytes.Buffer
	require.NoError(t, FormatJUnit(&buf, run))
	var suite parsedSuite
	require.NoError(t, xml.Unmarshal(buf.Bytes(), &suite))
	require.Len(t, suite.Cases, 1)
	assert.Equal(t, "https://x/?a=1&b=<2>", suite.Cases[0].Name)
	assert.Equal(t, "g<&>", suite.Cases[0].Classname)
	require.NotNil(t, suite.Cases[0].Failure)
	assert.Contains(t, suite.Cases[0].Failure.Text, "bad <a href=\"x\">&</a>\nsecond line")
}

func TestFormatJUnitRunProblems(t *testing.T) {
	run := sampleRun()
	run.Truncated = true
	var buf bytes.Buffer
	require.NoError(t, FormatJUnit(&buf, run))
	var suite parsedSuite
	require.NoError(t, xml.Unmarshal(buf.Bytes(), &suite))
	assert.Equal(t, 4, suite.Tests)
	assert.Equal(t, 2, suite.Errors)
	require.Len(t, suite.Cases, 4)
	last := suite.Cases[3]
	assert.Equal(t, "walker", last.Classname)
	require.NotNil(t, last.Error)
	assert.Equal(t, "crawl truncated: max pages reached", last.Error.Message)
}

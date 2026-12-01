package ci

import (
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

type junitSuite struct {
	XMLName  xml.Name    `xml:"testsuite"`
	Name     string      `xml:"name,attr"`
	Tests    int         `xml:"tests,attr"`
	Failures int         `xml:"failures,attr"`
	Errors   int         `xml:"errors,attr"`
	Skipped  int         `xml:"skipped,attr"`
	Cases    []junitCase `xml:"testcase"`
}

type junitCase struct {
	Classname string        `xml:"classname,attr"`
	Name      string        `xml:"name,attr"`
	Failure   *junitProblem `xml:"failure,omitempty"`
	Error     *junitProblem `xml:"error,omitempty"`
	Skipped   *junitSkipped `xml:"skipped,omitempty"`
}

type junitProblem struct {
	Message string `xml:"message,attr"`
	Type    string `xml:"type,attr"`
	Text    string `xml:",chardata"`
}

type junitSkipped struct {
	Message string `xml:"message,attr"`
}

func FormatJUnit(w io.Writer, run Run) error {
	s := run.Summary()
	suite := junitSuite{
		Name:     "walker-shapes",
		Tests:    s.Pages,
		Failures: s.Failed,
		Errors:   s.Errors,
		Skipped:  s.Skipped,
	}
	for _, r := range run.Results {
		c := junitCase{Classname: r.Group, Name: r.URL}
		switch r.State {
		case StateSkipped:
			c.Skipped = &junitSkipped{Message: r.Reason}
		case StateError:
			c.Error = &junitProblem{Message: r.Reason, Type: "load"}
		case StateValidated:
			if reasons := run.Policy.Breaks(r); len(reasons) > 0 {
				c.Failure = &junitProblem{Message: strings.Join(reasons, ", "), Type: "shape", Text: junitFindings(r)}
			}
		}
		suite.Cases = append(suite.Cases, c)
	}
	for _, problem := range run.Problems() {
		suite.Cases = append(suite.Cases, junitCase{Classname: "walker", Name: "run", Error: &junitProblem{Message: problem, Type: "run"}})
		suite.Tests++
		suite.Errors++
	}
	out := &errWriter{w: w}
	out.printf("%s", xml.Header)
	body, err := xml.MarshalIndent(suite, "", "  ")
	if err != nil {
		return err
	}
	out.printf("%s\n", body)
	return out.err
}

func junitFindings(r PageResult) string {
	if r.Report == nil {
		return ""
	}
	lines := make([]string, 0, len(r.Report.Findings))
	for _, f := range r.Report.Findings {
		lines = append(lines, fmt.Sprintf("%s %s %s: %s (%s)", f.Severity, f.Rule, f.Path, f.Message, f.Source))
	}
	return strings.Join(lines, "\n")
}

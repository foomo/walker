package ci

import (
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
)

type junitSuite struct {
	XMLName   xml.Name    `xml:"testsuite"`
	Name      string      `xml:"name,attr"`
	Tests     int         `xml:"tests,attr"`
	Failures  int         `xml:"failures,attr"`
	Errors    int         `xml:"errors,attr"`
	Skipped   int         `xml:"skipped,attr"`
	Time      string      `xml:"time,attr,omitempty"`
	Timestamp string      `xml:"timestamp,attr,omitempty"`
	Cases     []junitCase `xml:"testcase"`
}

type junitSuites struct {
	XMLName xml.Name `xml:"testsuites"`
	Suites  []junitSuite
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
	// only this suite carries the time: tools add up the suites of a file
	if run.Duration > 0 {
		suite.Time = strconv.FormatFloat(run.Duration.Seconds(), 'f', 3, 64)
	}
	if !run.Started.IsZero() {
		suite.Timestamp = run.Started.UTC().Format("2006-01-02T15:04:05")
	}
	for _, r := range run.Results {
		c := junitCase{Classname: r.Group, Name: r.URL}
		switch r.State {
		case StateSkipped:
			c.Skipped = &junitSkipped{Message: r.Reason}
		case StateError:
			c.Error = &junitProblem{Message: r.Reason, Type: "load"}
		case StateValidated, StateChecked:
			if reasons := run.Policy.Breaks(r); len(reasons) > 0 {
				c.Failure = &junitProblem{Message: strings.Join(ReasonTexts(reasons), ", "), Type: junitType(r), Text: junitFindings(r)}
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
	var doc any = suite
	if len(run.Rules) > 0 {
		doc = junitSuites{Suites: []junitSuite{suite, junitChecks(run)}}
	}
	body, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	out.printf("%s\n", body)
	return out.err
}

func junitType(r PageResult) string {
	if r.Report == nil {
		return "check"
	}
	return "shape"
}

// maxJUnitURLs is how many failing urls a rule's test case lists
const maxJUnitURLs = 10

// junitChecks has a test case per rule, named like the criterion it checks, so
// the report reads like the ticket
func junitChecks(run Run) junitSuite {
	suite := junitSuite{Name: "walker-checks"}
	for _, rule := range run.Rules {
		c := junitCase{Classname: "walker-checks", Name: label(rule.ID, rule.Tags)}
		var lines []string
		pages, hosts := map[string]bool{}, map[string]bool{}
		for _, r := range run.Results {
			for _, f := range r.Checks {
				if f.Rule == rule.ID && run.Policy.Fails(LevelOf(f.Level)) {
					lines = append(lines, where(f)+": "+f.Message)
					pages[r.URL] = true
				}
			}
		}
		for _, h := range run.Hosts {
			for _, f := range h.Checks {
				if f.Rule == rule.ID && run.Policy.Fails(LevelOf(f.Level)) {
					lines = append(lines, f.URL+": "+f.Message)
					hosts[h.Host] = true
				}
			}
		}
		if len(lines) > 0 {
			shown := lines
			if len(shown) > maxJUnitURLs {
				shown = append(shown[:maxJUnitURLs:maxJUnitURLs], fmt.Sprintf("... and %d more", len(lines)-maxJUnitURLs))
			}
			c.Failure = &junitProblem{
				Message: junitCount(len(lines), len(pages), len(hosts)),
				Type:    "check",
				Text:    strings.Join(shown, "\n"),
			}
			suite.Failures++
		}
		suite.Tests++
		suite.Cases = append(suite.Cases, c)
	}
	return suite
}

func junitCount(findings, pages, hosts int) string {
	switch {
	case hosts == 0:
		return fmt.Sprintf("%d findings on %d pages", findings, pages)
	case pages == 0:
		return fmt.Sprintf("%d findings on %d hosts", findings, hosts)
	}
	return fmt.Sprintf("%d findings on %d pages and %d hosts", findings, pages, hosts)
}

func junitFindings(r PageResult) string {
	var lines []string
	if r.Report != nil {
		for _, f := range r.Report.Findings {
			lines = append(lines, fmt.Sprintf("%s %s %s: %s (%s)", f.Severity, label(f.Rule, f.Tags), f.Path, f.Message, f.Source))
		}
	}
	for _, f := range r.Checks {
		lines = append(lines, fmt.Sprintf("%s %s: %s (%s)", f.Level, ruleLabel(f), f.Message, where(f)))
	}
	return strings.Join(lines, "\n")
}

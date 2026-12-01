package ci

import (
	"fmt"

	"github.com/foomo/walker/go/internal/semanticshape"
)

type State string

const (
	StateValidated State = "validated"
	StateSkipped   State = "skipped"
	StateError     State = "error"
)

type PageResult struct {
	URL    string
	Status int
	Group  string
	State  State
	Reason string
	Report *semanticshape.Report
}

// Policy decides when a validated page fails. FailOn is "error", "warn" or
// "none"; empty means "error". MinScore is a percentage, 0 turns it off.
type Policy struct {
	FailOn   string
	MinScore float64
}

// Breaks returns why the page fails the policy, nothing for a page that
// passes or was not validated.
func (p Policy) Breaks(r PageResult) (reasons []string) {
	if r.State != StateValidated || r.Report == nil {
		return nil
	}
	errors := r.Report.Count(semanticshape.SeverityError)
	warnings := r.Report.Count(semanticshape.SeverityWarn)
	switch p.FailOn {
	case "none":
	case "warn":
		if errors > 0 {
			reasons = append(reasons, fmt.Sprintf("%d error findings", errors))
		}
		if warnings > 0 {
			reasons = append(reasons, fmt.Sprintf("%d warn findings", warnings))
		}
	default:
		if errors > 0 {
			reasons = append(reasons, fmt.Sprintf("%d error findings", errors))
		}
	}
	if p.MinScore > 0 && r.Report.Score != nil && r.Report.Score.Max > 0 && r.Report.Percent() < p.MinScore {
		reasons = append(reasons, fmt.Sprintf("score %.1f%% is below %g%%", r.Report.Percent(), p.MinScore))
	}
	return reasons
}

type Run struct {
	Results   []PageResult
	Policy    Policy
	ShapeRoot string
	Truncated bool
}

type Summary struct {
	Pages     int
	Validated int
	Skipped   int
	Errors    int
	Failed    int
}

func (r Run) Summary() (s Summary) {
	s.Pages = len(r.Results)
	for _, res := range r.Results {
		switch res.State {
		case StateValidated:
			s.Validated++
			if len(r.Policy.Breaks(res)) > 0 {
				s.Failed++
			}
		case StateSkipped:
			s.Skipped++
		case StateError:
			s.Errors++
		}
	}
	return s
}

// ExitCode is 0 for a clean run, 2 if a page could not be validated, the
// crawl was cut short or nothing was validated, 3 if the policy is broken.
func (r Run) ExitCode() int {
	s := r.Summary()
	switch {
	case s.Errors > 0, r.Truncated, s.Validated == 0:
		return 2
	case s.Failed > 0:
		return 3
	}
	return 0
}

// Problems are the reasons a run exits 2 that no page can be blamed for
func (r Run) Problems() (problems []string) {
	if r.Truncated {
		problems = append(problems, "crawl truncated: max pages reached")
	}
	if r.Summary().Validated == 0 {
		problems = append(problems, "no page was validated")
	}
	return problems
}

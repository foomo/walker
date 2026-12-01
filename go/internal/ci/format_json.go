package ci

import (
	"encoding/json"
	"io"
)

type jsonReport struct {
	Truncated bool        `json:"truncated"`
	ShapeRoot string      `json:"shapeRoot"`
	Summary   jsonSummary `json:"summary"`
	Pages     []jsonPage  `json:"pages"`
}

type jsonSummary struct {
	Pages     int `json:"pages"`
	Validated int `json:"validated"`
	Skipped   int `json:"skipped"`
	Errors    int `json:"errors"`
	Failed    int `json:"failed"`
}

type jsonPage struct {
	URL      string        `json:"url"`
	Status   int           `json:"status"`
	Group    string        `json:"group"`
	Shape    string        `json:"shape"`
	State    State         `json:"state"`
	Reason   string        `json:"reason"`
	Failed   bool          `json:"failed"`
	Reasons  []string      `json:"reasons"`
	Score    *jsonScore    `json:"score"`
	Penalty  int           `json:"penalty"`
	Findings []jsonFinding `json:"findings"`
}

type jsonScore struct {
	Points  int     `json:"points"`
	Max     int     `json:"max"`
	Percent float64 `json:"percent"`
}

type jsonFinding struct {
	Severity string `json:"severity"`
	Rule     string `json:"rule"`
	Path     string `json:"path"`
	Message  string `json:"message"`
	Locator  string `json:"locator"`
	Source   string `json:"source"`
	Penalty  int    `json:"penalty"`
}

func FormatJSON(w io.Writer, run Run) error {
	s := run.Summary()
	doc := jsonReport{
		Truncated: run.Truncated,
		ShapeRoot: run.ShapeRoot,
		Summary:   jsonSummary{Pages: s.Pages, Validated: s.Validated, Skipped: s.Skipped, Errors: s.Errors, Failed: s.Failed},
		Pages:     make([]jsonPage, 0, len(run.Results)),
	}
	for _, r := range run.Results {
		reasons := run.Policy.Breaks(r)
		page := jsonPage{
			URL:      r.URL,
			Status:   r.Status,
			Group:    r.Group,
			State:    r.State,
			Reason:   r.Reason,
			Failed:   len(reasons) > 0,
			Reasons:  append([]string{}, reasons...),
			Findings: []jsonFinding{},
		}
		if r.Report != nil {
			page.Shape = r.Report.Shape
			page.Penalty = r.Report.Penalty
			if r.Report.Score != nil {
				page.Score = &jsonScore{Points: r.Report.Score.Points, Max: r.Report.Score.Max, Percent: r.Report.Percent()}
			}
			for _, f := range r.Report.Findings {
				page.Findings = append(page.Findings, jsonFinding{
					Severity: string(f.Severity),
					Rule:     f.Rule,
					Path:     f.Path,
					Message:  f.Message,
					Locator:  f.Locator,
					Source:   f.Source,
					Penalty:  f.Penalty,
				})
			}
		}
		doc.Pages = append(doc.Pages, page)
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}

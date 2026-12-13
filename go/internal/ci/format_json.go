package ci

import (
	"encoding/json"
	"io"
	"time"
)

type jsonReport struct {
	StartedAt  string      `json:"startedAt,omitempty"`
	DurationMs int64       `json:"durationMs,omitempty"`
	Truncated  bool        `json:"truncated"`
	ShapeRoot  string      `json:"shapeRoot"`
	Summary    jsonSummary `json:"summary"`
	Rules      []jsonRule  `json:"rules,omitempty"`
	Hosts      []jsonHost  `json:"hosts,omitempty"`
	Pages      []jsonPage  `json:"pages"`
}

type jsonSummary struct {
	Pages     int `json:"pages"`
	Validated int `json:"validated"`
	Checked   int `json:"checked,omitempty"`
	Skipped   int `json:"skipped"`
	Errors    int `json:"errors"`
	Failed    int `json:"failed"`

	Hosts        int `json:"hosts,omitempty"`
	HostsFailed  int `json:"hostsFailed,omitempty"`
	HostsSkipped int `json:"hostsSkipped,omitempty"`
}

type jsonHost struct {
	Host    string      `json:"host"`
	Skipped bool        `json:"skipped,omitempty"`
	Reason  string      `json:"reason,omitempty"`
	Failed  bool        `json:"failed"`
	Checks  []jsonCheck `json:"checks,omitempty"`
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
	Probe    bool          `json:"probe,omitempty"`
	Checks   []jsonCheck   `json:"checks,omitempty"`
	Vitals   *jsonVitals   `json:"vitals,omitempty"`
}

type jsonRule struct {
	ID   string   `json:"id"`
	Tags []string `json:"tags,omitempty"`
	Type string   `json:"type"`
}

type jsonCheck struct {
	Level   string   `json:"level"`
	Rule    string   `json:"rule"`
	Tags    []string `json:"tags,omitempty"`
	URL     string   `json:"url"`
	Source  string   `json:"source,omitempty"`
	Message string   `json:"message"`
}

type jsonScore struct {
	Points  int     `json:"points"`
	Max     int     `json:"max"`
	Percent float64 `json:"percent"`
}

type jsonFinding struct {
	Severity string   `json:"severity"`
	Rule     string   `json:"rule"`
	Tags     []string `json:"tags,omitempty"`
	Path     string   `json:"path"`
	Message  string   `json:"message"`
	Locator  string   `json:"locator"`
	Source   string   `json:"source"`
	Penalty  int      `json:"penalty"`
}

func FormatJSON(w io.Writer, run Run) error {
	s := run.Summary()
	doc := jsonReport{
		Truncated: run.Truncated,
		ShapeRoot: run.ShapeRoot,
		Summary:   jsonSummary{Pages: s.Pages, Validated: s.Validated, Checked: s.Checked, Skipped: s.Skipped, Errors: s.Errors, Failed: s.Failed, Hosts: s.Hosts, HostsFailed: s.HostsFailed, HostsSkipped: s.HostsSkipped},
		Pages:     make([]jsonPage, 0, len(run.Results)),
	}
	if !run.Started.IsZero() {
		doc.StartedAt = run.Started.UTC().Format(time.RFC3339)
	}
	doc.DurationMs = run.Duration.Milliseconds()
	for _, h := range run.Hosts {
		host := jsonHost{Host: h.Host, Skipped: h.Skipped, Reason: h.Reason, Failed: len(run.Policy.BreaksHost(h)) > 0}
		for _, f := range h.Checks {
			host.Checks = append(host.Checks, jsonCheck{Level: string(f.Level), Rule: f.Rule, Tags: f.Tags, URL: f.URL, Source: f.Source, Message: f.Message})
		}
		doc.Hosts = append(doc.Hosts, host)
	}
	for _, rule := range run.Rules {
		doc.Rules = append(doc.Rules, jsonRule{ID: rule.ID, Tags: rule.Tags, Type: rule.Type})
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
			Reasons:  append([]string{}, ReasonTexts(reasons)...),
			Findings: []jsonFinding{},
			Probe:    r.Probe,
			Vitals:   jsonVitalsOf(r.Vitals),
		}
		for _, f := range r.Checks {
			page.Checks = append(page.Checks, jsonCheck{Level: string(f.Level), Rule: f.Rule, Tags: f.Tags, URL: f.URL, Source: f.Source, Message: f.Message})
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
					Tags:     f.Tags,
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

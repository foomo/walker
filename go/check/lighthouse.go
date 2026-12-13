package check

import (
	"context"
	"net/http"
	"time"

	"github.com/foomo/walker/go/internal/ci"
	"github.com/foomo/walker/go/internal/lighthouse"
	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
)

// Auditor runs Lighthouse on a page for the web-vitals rules and returns what
// it measured, see Lighthouse. Without one those rules fail, they do not pass
// unchecked.
type Auditor interface {
	Audit(ctx context.Context, pageURL string, opts AuditOptions) (Metrics, error)
}

// AuditOptions say how a page is audited: the form factor, mobile or desktop,
// and the request headers, the user agent among them.
type AuditOptions struct {
	FormFactor string
	Header     http.Header
}

// Metrics is what one Lighthouse run measured. Missing lists the audits the
// report did not have, so a rule that needs one fails instead of passing.
type Metrics struct {
	Version     string
	LCP         time.Duration
	FCP         time.Duration
	TBT         time.Duration
	LongestTask time.Duration
	CLS         float64
	// Score is the performance score, 0 to 100
	Score      float64
	LCPElement *Element
	Shifts     []Element
	Missing    []string
}

// Element is an element Lighthouse names: the largest contentful paint or a
// layout shift.
type Element struct {
	Tag      string
	Selector string
	Snippet  string
	// Score is the layout shift value of the element
	Score float64
}

// Vitals is what the web-vitals and ttfb rules measured on a page.
type Vitals struct {
	FormFactor        string
	Runs              int
	LighthouseVersion string
	LCP               time.Duration
	FCP               time.Duration
	TBT               time.Duration
	LongestTask       time.Duration
	TTFB              time.Duration
	CLS               float64
	// Score is the Lighthouse performance score, 0 to 100
	Score          float64
	LCPElement     Element
	TTFBPercentile int
	TTFBRequests   int
}

// Lighthouse returns an Auditor that runs the Lighthouse CLI, one process per
// audit and one at a time. name is a path or a name on PATH; empty or "auto"
// looks at $LIGHTHOUSE_BIN, then PATH.
func Lighthouse(name string) (Auditor, error) {
	l, err := lighthouse.New(name)
	if err != nil {
		return nil, err
	}
	return lighthouseAuditor{l}, nil
}

type lighthouseAuditor struct{ l *lighthouse.Lighthouse }

func (a lighthouseAuditor) Audit(ctx context.Context, pageURL string, opts AuditOptions) (Metrics, error) {
	m, err := a.l.Audit(ctx, pageURL, sitecheck.AuditOptions{FormFactor: opts.FormFactor, Header: opts.Header})
	return metricsFromInternal(m), err
}

// internalAuditor adapts an Auditor to the one the run takes
type internalAuditor struct{ a Auditor }

func (w internalAuditor) Audit(ctx context.Context, target string, opts sitecheck.AuditOptions) (sitecheck.Metrics, error) {
	m, err := w.a.Audit(ctx, target, AuditOptions{FormFactor: opts.FormFactor, Header: opts.Header})
	return metricsToInternal(m), err
}

func internalOf(a Auditor) ci.Auditor {
	if a == nil {
		return nil
	}
	return internalAuditor{a}
}

func elementToInternal(e Element) vo.VitalsElement {
	return vo.VitalsElement{Tag: e.Tag, Selector: e.Selector, Snippet: e.Snippet, Score: e.Score}
}

func elementFromInternal(e vo.VitalsElement) Element {
	return Element{Tag: e.Tag, Selector: e.Selector, Snippet: e.Snippet, Score: e.Score}
}

func metricsToInternal(m Metrics) sitecheck.Metrics {
	out := sitecheck.Metrics{
		Version: m.Version, LCP: m.LCP, FCP: m.FCP, TBT: m.TBT, LongestTask: m.LongestTask,
		CLS: m.CLS, Score: m.Score, Missing: m.Missing,
	}
	if m.LCPElement != nil {
		e := elementToInternal(*m.LCPElement)
		out.LCPElement = &e
	}
	for _, s := range m.Shifts {
		out.Shifts = append(out.Shifts, elementToInternal(s))
	}
	return out
}

func metricsFromInternal(m sitecheck.Metrics) Metrics {
	out := Metrics{
		Version: m.Version, LCP: m.LCP, FCP: m.FCP, TBT: m.TBT, LongestTask: m.LongestTask,
		CLS: m.CLS, Score: m.Score, Missing: m.Missing,
	}
	if m.LCPElement != nil {
		e := elementFromInternal(*m.LCPElement)
		out.LCPElement = &e
	}
	for _, s := range m.Shifts {
		out.Shifts = append(out.Shifts, elementFromInternal(s))
	}
	return out
}

func vitalsFromInternal(v *vo.WebVitals) *Vitals {
	if v == nil {
		return nil
	}
	return &Vitals{
		FormFactor: v.FormFactor, Runs: v.Runs, LighthouseVersion: v.LighthouseVersion,
		LCP: v.LCP, FCP: v.FCP, TBT: v.TBT, LongestTask: v.LongestTask, TTFB: v.TTFB,
		CLS: v.CLS, Score: v.Score, LCPElement: elementFromInternal(v.LCPElement),
		TTFBPercentile: v.TTFBPercentile, TTFBRequests: v.TTFBRequests,
	}
}

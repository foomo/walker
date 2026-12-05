package ci

import (
	"context"
	"errors"
	"net/http"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
)

// Auditor runs Lighthouse on a page and returns what it measured.
type Auditor interface {
	Audit(ctx context.Context, target string, opts sitecheck.AuditOptions) (sitecheck.Metrics, error)
}

var errNoAuditor = errors.New("the rule measures with Lighthouse, which takes --lighthouse")

type auditKey struct {
	url, factor string
	sendHeaders bool
}

type auditGroup struct {
	auditKey
	targets []sitecheck.PageTarget
}

// checkVitals audits the selected pages one after the other. Rules that select
// the same page with the same form factor and header policy share the audits:
// the page is audited as often as the most demanding of them wants, and each
// rule judges its own first runs.
func checkVitals(rules *sitecheck.Rules, results []PageResult, opts ValidateOptions) {
	urls, byPage := loadedURLs(results)
	targets := rules.SelectPages("web-vitals", urls)
	if len(targets) == 0 {
		return
	}
	if opts.Auditor == nil {
		reported := map[string]bool{}
		for _, t := range targets {
			if !reported[t.Rule] {
				reported[t.Rule] = true
				addFindings(&results[byPage[t.URL]], t.Rule, t.Unavailable(errNoAuditor.Error()))
			}
		}
		return
	}

	var groups []*auditGroup
	index := map[auditKey]*auditGroup{}
	for _, t := range targets {
		plan := t.VitalsPlan()
		key := auditKey{t.URL, plan.FormFactor, plan.SendHeaders}
		if index[key] == nil {
			index[key] = &auditGroup{auditKey: key}
			groups = append(groups, index[key])
		}
		index[key].targets = append(index[key].targets, t)
	}

	stopped := map[string]bool{}
	live := func(g *auditGroup) (out []sitecheck.PageTarget) {
		for _, t := range g.targets {
			if !stopped[t.Rule] {
				out = append(out, t)
			}
		}
		return out
	}
	ctx := contextOf(opts)
	for _, g := range groups {
		targets := live(g)
		if len(targets) == 0 {
			continue
		}
		wanted := 0
		for _, t := range targets {
			wanted = max(wanted, t.VitalsPlan().Runs)
		}
		res := &results[byPage[g.url]]
		var runs []sitecheck.Metrics
		var auditErr error
		for i := 0; i < wanted; i++ {
			m, err := opts.Auditor.Audit(ctx, g.url, sitecheck.AuditOptions{FormFactor: g.factor, Header: auditHeader(opts, g.sendHeaders)})
			if err != nil {
				auditErr = err
				break
			}
			if i == 0 {
				for _, t := range targets {
					if finding, wrong := t.CheckVersion(m.Version); wrong {
						addFindings(res, t.Rule, finding)
						stopped[t.Rule] = true
					}
				}
				if targets = live(g); len(targets) == 0 {
					break
				}
			}
			runs = append(runs, m)
		}
		if len(targets) == 0 {
			continue
		}
		if auditErr != nil {
			for _, t := range targets {
				addFindings(res, t.Rule, t.Failed("lighthouse", auditErr))
			}
			continue
		}
		for _, t := range targets {
			addFindings(res, t.Rule, t.CheckVitals(runs)...)
		}
		setVitals(res, targets[0].Summary(runs))
	}
}

// setVitals keeps the first Lighthouse measurement of a page and the TTFB a
// ttfb rule may have put there before.
func setVitals(res *PageResult, measured vo.WebVitals) {
	switch {
	case res.Vitals == nil:
		res.Vitals = &measured
	case res.Vitals.FormFactor == "":
		measured.TTFB, measured.TTFBPercentile, measured.TTFBRequests = res.Vitals.TTFB, res.Vitals.TTFBPercentile, res.Vitals.TTFBRequests
		res.Vitals = &measured
	}
}

func auditHeader(opts ValidateOptions, send bool) http.Header {
	header := http.Header{"User-Agent": {opts.Agent}}
	if send {
		for k, v := range opts.Headers {
			header[http.CanonicalHeaderKey(k)] = v
		}
	}
	return header
}

package ci

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/foomo/walker/go/internal/config"
	"github.com/foomo/walker/go/internal/crawler"
	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
)

type CrawlOptions struct {
	// ShapeRoot and Checks are used instead of the files named in the config,
	// nil leaves it to the config
	ShapeRoot *semanticshape.Root
	Checks    *sitecheck.Rules
	// Probe are the options of the requests for the probes of Checks, which
	// are fetched after the crawl unless the crawl visited them; Checks and
	// Context are set by Crawl
	Probe ValidateOptions
	// MaxPages stops the crawl once this many pages are done, 0 is no limit
	MaxPages int
	// PollEvery is how often the crawl is checked for MaxPages and progress
	PollEvery time.Duration
}

// Crawl runs one cycle of the walker for conf and returns what it found. The
// schedule of conf is ignored. A done ctx stops the crawl and returns its error.
func Crawl(ctx context.Context, conf *config.Config, opts CrawlOptions) (results []PageResult, truncated bool, err error) {
	if opts.PollEvery <= 0 {
		opts.PollEvery = 500 * time.Millisecond
	}
	c := *conf
	c.Interval, c.Offset = idleSchedule(time.Now())

	w := crawler.New(nil)
	var chanStatus chan vo.Status
	if opts.ShapeRoot != nil || opts.Checks != nil {
		chanStatus, err = w.WalkLoaded(&c, opts.ShapeRoot, opts.Checks, nil, nil, nil, nil)
	} else {
		chanStatus, err = w.Walk(&c, nil, nil, nil, nil)
	}
	if err != nil {
		w.Stop()
		return nil, false, err
	}
	slog.Info("crawling", "target", c.Target.BaseURL, "paths", c.Target.Paths, "concurrency", c.Concurrency)

	var (
		status        vo.Status
		ticker        = time.NewTicker(opts.PollEvery)
		lastProgress  = time.Now()
		progressEvery = 5 * time.Second
	)
	defer ticker.Stop()
loop:
	for {
		select {
		case <-ctx.Done():
			w.Stop()
			return nil, false, ctx.Err()
		case status = <-chanStatus:
			w.Stop()
			break loop
		case <-ticker.C:
			st := w.GetStatus()
			if time.Since(lastProgress) >= progressEvery {
				slog.Info("crawling", "pages", len(st.Results))
				lastProgress = time.Now()
			}
			if opts.MaxPages > 0 && st.Running && len(st.Results) >= opts.MaxPages {
				status = w.Stop()
				truncated = true
				break loop
			}
		}
	}

	var startURLs []string
	for _, p := range c.Target.Paths {
		startURLs = append(startURLs, strings.TrimRight(c.Target.BaseURL, "/")+p)
	}
	results = FromStatus(status, startURLs)
	results = append(results, crawlProbes(ctx, results, c.Target.BaseURL, opts)...)
	across := opts.Probe
	across.Checks, across.Context = opts.Checks, ctx
	checkAcrossPages(opts.Checks, results, across)
	return results, truncated, nil
}

// idleSchedule is a 24h interval whose first slot starts at now, so the walker
// idles once the first cycle is complete and Stop never interrupts the requests
// of a second one, whatever the time of day.
// crawlProbes fetches the probes of the checks that the crawl did not visit
func crawlProbes(ctx context.Context, crawled []PageResult, base string, opts CrawlOptions) []PageResult {
	if opts.Checks == nil {
		return nil
	}
	seen := map[string]bool{}
	for _, r := range crawled {
		seen[r.URL] = true
	}
	var urls []string
	for _, probe := range opts.Checks.Probes {
		probe = ResolveProbe(base, probe)
		if !seen[probe] {
			seen[probe] = true
			urls = append(urls, probe)
		}
	}
	if len(urls) == 0 {
		return nil
	}
	po := opts.Probe
	po.Checks, po.Context = opts.Checks, ctx
	return Probes(urls, po)
}

func idleSchedule(now time.Time) (interval, offset time.Duration) {
	y, m, d := now.Date()
	return 24 * time.Hour, now.Sub(time.Date(y, m, d, 0, 0, 0, 0, now.Location()))
}

// FromStatus turns a crawl into page results sorted by URL. A start URL that
// did not load is an error; any other page that did not load, is not html or
// has no group and no default shape is skipped, a page with a group that has
// no shape of its own is an error, also if the default shape could stand in.
func FromStatus(st vo.Status, startURLs []string) []PageResult {
	starts := map[string]bool{}
	for _, u := range startURLs {
		starts[u] = true
	}
	var results []PageResult
	seen := map[string]bool{}
	for key, r := range st.Results {
		url := r.TargetURL
		if url == "" {
			url = key
		}
		seen[url] = true
		res := PageResult{URL: url, Status: r.Code, Group: r.Group, Checks: r.Checks, Ran: r.RulesRun, Hosts: r.Hosts, Subresources: r.Subresources, CrossPage: r.CrossPage, LinkSets: r.LinkSets, RefSets: r.RefSets, Start: starts[url]}
		loadFailure := ""
		switch {
		case r.Error != "":
			loadFailure = r.Error
		case r.Code != 200:
			loadFailure = fmt.Sprintf("HTTP %d", r.Code)
		}
		switch {
		case loadFailure != "":
			res.State, res.Reason = StateSkipped, loadFailure
			if starts[url] {
				res.State = StateError
			}
		case r.ValidationError != "":
			res.Reason = r.ValidationError
			res.State = StateError
			if r.Group == defaultGroup {
				res.State = StateSkipped
			}
		case r.ValidationReport == nil && strings.Contains(strings.ToLower(r.ContentType), "html"):
			// without a shape root nothing validates the page, the checks looked at it
			res.State = StateChecked
		case r.ValidationReport == nil:
			res.State, res.Reason = StateSkipped, "not html"
		case r.Group != defaultGroup && r.ValidationReport.Shape == "/default":
			res.State = StateError
			res.Reason = fmt.Sprintf("no shape for group %q, the default shape would apply", r.Group)
		default:
			res.State, res.Report = StateValidated, r.ValidationReport
		}
		results = append(results, res)
	}
	for _, u := range startURLs {
		if !seen[u] {
			results = append(results, PageResult{URL: u, State: StateError, Reason: "start page was not crawled", Start: true})
		}
	}
	sort.Slice(results, func(i, j int) bool { return results[i].URL < results[j].URL })
	return results
}

package crawler

import (
	"context"
	"log/slog"
	"maps"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/temoto/robotstxt"
)

const (
	progressEvery = 10 * time.Second
	// the loop looks at its deadlines at least this often
	tickEvery    = time.Second
	scrapeWindow = time.Minute
)

// loop is the state of the scrape loop - only its goroutine touches it
type loop struct {
	w *Walker

	// the walk, set by configure
	ctx              context.Context
	cancel           context.CancelFunc
	configured       bool
	scraper          scraper
	paths            []string
	concurrency      int
	ignoreRobots     bool
	limits           linkLimitations
	robotsGroup      *robotstxt.Group
	linkListFilter   LinkListFilterFunc
	resultModifier   ScrapeResultModifierFunc
	pool             *clientPool
	interval, offset time.Duration
	chanLoopComplete chan vo.Status

	// the cycle
	jobs    map[string]bool
	results map[string]vo.ScrapeResult
	// running counts the requests in flight, an aborted cycle's too - their
	// clients are busy until the results are in
	running int
	// cycle numbers the scrape cycles - a busy client remembers the cycle it
	// was dispatched in, results of an aborted cycle are dropped
	cycle      int
	dispatched map[*poolClient]int

	cycleStart, cycleStarted, nextCycle, completedAt time.Time
	cycleCompleted, deadlineLogged                   bool
	progressLogged                                   time.Time
	waitTimer                                        *time.Timer
	chanNextCycle                                    <-chan time.Time
	completeStatus                                   *vo.Status
}

func newLoop(w *Walker) *loop {
	return &loop{
		w:          w,
		cancel:     func() {},
		paths:      []string{},
		dispatched: map[*poolClient]int{},
	}
}

func (l *loop) run() {
	defer close(l.w.chanDone)
	defer func() { l.cancel() }()
	ticker := time.NewTicker(tickEvery)
	defer ticker.Stop()
	for {
		if l.configured {
			l.logProgress()
			l.dispatch()
			l.completeCycle()
		}
		var walkDone <-chan struct{}
		if l.ctx != nil {
			walkDone = l.ctx.Done()
		}
		select {
		case <-ticker.C:
		case <-l.chanNextCycle:
			l.restart(l.nextCycle)
		case st := <-l.w.chanStart:
			st.reply <- l.configure(st)
		case reply := <-l.w.chanStatus:
			reply <- l.status()
		case reply := <-l.w.chanStatuses:
			st := statuses{complete: l.completeStatus}
			if l.isRunning() {
				running := l.status()
				st.running = &running
			}
			reply <- st
		case reply := <-l.w.chanRestart:
			if !l.configured {
				reply <- false
				break
			}
			slog.Info("new scrape cycle requested", "aborted", l.isRunning(), "pages", len(l.results), "open", len(l.jobs))
			l.restart(cycleSlot(time.Now(), l.interval, l.offset))
			reply <- true
		case reply := <-l.w.chanStop:
			slog.Info("walker stopped", "pages", len(l.results), "running", l.isRunning())
			reply <- l.status()
			return
		case <-walkDone:
			slog.Info("walker stopped with the context of its walk", "pages", len(l.results), "running", l.isRunning())
			return
		case r := <-l.w.chanResult:
			l.handleResult(r)
		}
	}
}

func (l *loop) isRunning() bool {
	return l.configured && !l.cycleCompleted
}

func (l *loop) configure(st start) <-chan vo.Status {
	conf := st.conf
	l.cancel()
	l.ctx, l.cancel = context.WithCancel(st.ctx)
	l.robotsGroup = st.robotsGroup
	l.concurrency = conf.Concurrency
	l.ignoreRobots = conf.IgnoreRobots
	l.linkListFilter = st.opts.LinkListFilter
	l.resultModifier = st.opts.ResultModifier
	l.limits = linkLimitations{
		depth:               conf.Depth,
		paging:              conf.Paging,
		ignoreAllQueries:    conf.IgnoreAllQueries,
		ignorePathPrefixes:  conf.Ignore,
		includePathPrefixes: conf.Target.Paths,
		ignoreQueriesWith:   conf.IgnoreQueriesWith,
	}
	l.scraper = scraper{
		baseURL:        st.baseURL,
		groupHeader:    conf.GroupHeader,
		scrapeFunc:     st.opts.Scrape,
		validationFunc: st.opts.Validation,
		shapeRoot:      st.shapeRoot,
		checks:         st.checks,
		robots:         newChecksRobots(conf.Agent),
	}
	l.paths = conf.Target.Paths
	l.interval = conf.Interval
	l.offset = conf.Offset

	http2 := st.checks != nil && st.checks.NeedsHTTP2()
	if l.pool == nil || l.pool.agent != conf.Agent || l.pool.concurrency != conf.Concurrency || l.pool.useCookies != conf.UseCookies || l.pool.http2 != http2 {
		l.pool = newClientPool(conf.Concurrency, conf.Agent, conf.UseCookies, http2)
	}
	slog.Info("walk configured",
		"target", conf.Target.BaseURL,
		"paths", conf.Target.Paths,
		"concurrency", conf.Concurrency,
		"agent", conf.Agent,
		"cookies", conf.UseCookies,
		"depth", conf.Depth,
		"paging", conf.Paging,
		"ignore", conf.Ignore,
		"ignoreQueriesWith", conf.IgnoreQueriesWith,
		"ignoreAllQueries", conf.IgnoreAllQueries,
		"ignoreRobots", conf.IgnoreRobots,
		"interval", l.interval,
		"offset", l.offset,
	)
	if st.shapeRoot != nil {
		slog.Info("validating with a shape root", "root", conf.ShapeRoot, "groups", st.shapeRoot.Groups(), "default", st.shapeRoot.HasDefault(), "groupHeader", conf.GroupHeader)
	}
	if st.checks != nil {
		slog.Info("checking with rules", "file", conf.Checks, "rules", len(st.checks.List), "http2", http2)
	}
	if st.robotsGroup != nil {
		slog.Info("following robots.txt", "agent", conf.Agent)
	}

	l.configured = true
	l.restart(cycleSlot(time.Now(), l.interval, l.offset))
	l.chanLoopComplete = make(chan vo.Status, 1)
	return l.chanLoopComplete
}

func (l *loop) stopWaiting() {
	if l.waitTimer != nil {
		l.waitTimer.Stop()
	}
	l.waitTimer = nil
	l.chanNextCycle = nil
}

// restart begins the cycle of slot - the requests in flight of a cycle it
// aborts still free their clients, their results are dropped.
func (l *loop) restart(slot time.Time) {
	l.stopWaiting()
	l.cycleStart = slot
	l.cycleStarted = time.Now()
	l.cycleCompleted = false
	l.completedAt = time.Time{}
	l.nextCycle = time.Time{}
	l.deadlineLogged = false
	l.cycle++

	baseURL := l.scraper.baseURL
	target := baseURL.Scheme + "://" + baseURL.Host + baseURL.RawPath
	query := ""
	if len(baseURL.Query()) > 0 {
		query = "?" + baseURL.RawQuery
	}
	l.jobs = map[string]bool{}
	for _, p := range l.paths {
		l.jobs[target+p+query] = false
	}
	l.results = map[string]vo.ScrapeResult{}
	l.progressLogged = l.cycleStarted
	attrs := []any{"target", target, "paths", l.paths}
	if l.interval > 0 {
		attrs = append(attrs, "slot", l.cycleStart.Format(time.RFC3339), "deadline", l.cycleStart.Add(l.interval).Format(time.RFC3339))
	}
	slog.Info("scrape cycle started", attrs...)
}

func (l *loop) status() vo.Status {
	// a completed cycle is frozen at its end - speeds must not decay while waiting
	now := time.Now()
	if l.cycleCompleted {
		now = l.completedAt
	}
	first := now.Unix()
	windowFirst := now.Unix()
	windowCount := int64(0)
	for _, r := range l.results {
		if first > r.Time.Unix() {
			first = r.Time.Unix()
		}
		if now.Sub(r.Time) < scrapeWindow {
			if windowFirst > r.Time.Unix() {
				windowFirst = r.Time.Unix()
			}
			windowCount++
		}
	}
	total := int64(len(l.results))
	windowSeconds := now.Unix() - windowFirst
	totalSeconds := now.Unix() - first
	status := vo.Status{
		Results:              make(map[string]vo.ScrapeResult, len(l.results)),
		ScrapeSpeed:          perSecond(windowCount, windowSeconds),
		ScrapeSpeedAverage:   perSecond(total, totalSeconds),
		ScrapeWindowRequests: windowCount,
		ScrapeWindowSeconds:  windowSeconds,
		ScrapeTotalRequests:  total,
		ScrapeTotalSeconds:   totalSeconds,
		Jobs:                 make(map[string]bool, len(l.jobs)),
		Running:              l.isRunning(),
		Started:              l.cycleStarted,
		Completed:            l.completedAt,
		Paths:                l.paths,
	}
	maps.Copy(status.Results, l.results)
	maps.Copy(status.Jobs, l.jobs)
	if l.interval > 0 {
		status.CycleStart = l.cycleStart
		status.CycleDeadline = l.cycleStart.Add(l.interval)
		status.NextCycle = l.nextCycle
	}
	return status
}

func (l *loop) logProgress() {
	if l.interval > 0 && !l.deadlineLogged && len(l.jobs) > 0 && time.Now().After(l.cycleStart.Add(l.interval)) {
		l.deadlineLogged = true
		slog.Warn("scrape cycle exceeds its interval, continuing", "started", l.cycleStart, "interval", l.interval, "open", len(l.jobs))
	}
	if !l.cycleCompleted && time.Since(l.progressLogged) >= progressEvery {
		l.progressLogged = time.Now()
		slog.Info("scrape progress",
			"pages", len(l.results),
			"queued", len(l.jobs)-l.running,
			"active", l.running,
			"speed", formatSpeed(l.status().ScrapeSpeed),
			"elapsed", time.Since(l.cycleStarted).Round(time.Second),
		)
	}
}

// dispatch hands the open jobs to the free clients, up to the concurrency
func (l *loop) dispatch() {
	for jobURL, active := range l.jobs {
		if l.running >= l.concurrency {
			return
		}
		if active {
			continue
		}
		client := l.pool.free()
		if client == nil {
			return
		}
		l.running++
		l.jobs[jobURL] = true
		client.busy = true
		l.dispatched[client] = l.cycle
		go func(ctx context.Context, s scraper) {
			select {
			case l.w.chanResult <- s.scrape(ctx, client, jobURL):
			case <-l.w.chanDone:
			}
		}(l.ctx, l.scraper)
	}
}

// completeCycle ends a cycle without open jobs and requests: it idles until
// the next slot, or starts the next cycle right away.
func (l *loop) completeCycle() {
	if len(l.jobs) > 0 || l.running > 0 || l.cycleCompleted {
		return
	}
	l.cycleCompleted = true
	l.completedAt = time.Now()
	l.w.observer.CycleCompleted()
	overrun := false
	if l.interval > 0 {
		l.nextCycle = l.cycleStart.Add(l.interval)
		if !l.completedAt.Before(l.nextCycle) {
			overrun = true
			l.nextCycle = l.completedAt
		}
	}
	status := l.status()
	l.completeStatus = &status
	publishLatest(l.chanLoopComplete, status)

	failed, errorCodes := 0, 0
	for _, r := range l.results {
		switch {
		case r.Error != "":
			failed++
		case r.Code >= 400:
			errorCodes++
		}
	}
	completed := []any{
		"pages", len(l.results),
		"failed", failed,
		"errorCodes", errorCodes,
		"duration", l.completedAt.Sub(l.cycleStarted).Round(time.Millisecond),
		"speed", formatSpeed(status.ScrapeSpeedAverage),
	}
	switch {
	case l.interval == 0:
		slog.Info("scrape cycle completed, restarting", completed...)
		l.restart(l.completedAt)
	case overrun:
		l.w.observer.Overrun()
		slog.Warn("scrape cycle took longer than its interval, restarting immediately", append(completed, "interval", l.interval)...)
		l.restart(cycleSlot(l.completedAt, l.interval, l.offset))
	default:
		slog.Info("scrape cycle completed", append(completed, "next", l.nextCycle.Format(time.RFC3339))...)
		l.waitTimer = time.NewTimer(l.nextCycle.Sub(l.completedAt))
		l.chanNextCycle = l.waitTimer.C
	}
}

func (l *loop) handleResult(r scrapeResult) {
	l.running--
	r.client.busy = false
	resultCycle := l.dispatched[r.client]
	delete(l.dispatched, r.client)
	if resultCycle != l.cycle {
		slog.Debug("dropping a result of an aborted cycle", "url", r.result.TargetURL)
		return
	}
	delete(l.jobs, r.result.TargetURL)
	if l.resultModifier != nil {
		modified, err := l.resultModifier(r.result)
		if err != nil {
			slog.Error("could not modify scrape result", "url", r.result.TargetURL, "error", err)
		} else {
			r.result = modified
		}
	}
	r.result.Time = time.Now()
	l.results[r.result.TargetURL] = r.result
	l.w.observer.Request(r.result.Group, r.result.Code)

	newJobs := 0
	for link := range l.linksToScrape(r) {
		_, done := l.results[link]
		_, queued := l.jobs[link]
		if !done && !queued {
			l.jobs[link] = false
			newJobs++
		}
	}
	result := r.result
	if result.Error != "" {
		slog.Warn("page could not be scraped", "url", result.TargetURL, "duration", result.Duration.Round(time.Millisecond), "error", result.Error)
		return
	}
	slog.Debug("page scraped", "url", result.TargetURL, "code", result.Code, "duration", result.Duration.Round(time.Millisecond), "group", result.Group, "links", len(result.Links), "new", newJobs)
}

func (l *loop) linksToScrape(r scrapeResult) vo.LinkList {
	baseURL := l.scraper.baseURL
	if l.linkListFilter != nil {
		if r.result.Error != "" || r.doc == nil {
			return nil
		}
		links, err := l.linkListFilter(baseURL, r.docURL, r.doc)
		if err != nil {
			slog.Error("link list filter failed", "url", r.result.TargetURL, "error", err)
		}
		return links
	}
	if !l.ignoreRobots && strings.Contains(r.result.Structure.Robots, "nofollow") {
		return nil
	}
	return filterScrapeLinks(
		r.result.Links,
		baseURL,
		normalizedOrEmpty(baseURL, r.result.Structure.LinkNext),
		normalizedOrEmpty(baseURL, r.result.Structure.LinkPrev),
		l.limits,
		l.robotsGroup,
	)
}

func normalizedOrEmpty(baseURL *url.URL, link string) string {
	normalized, err := NormalizeLink(baseURL, link)
	if err != nil {
		return ""
	}
	return normalized.String()
}

// publishLatest never blocks the scrape loop - if nobody has received the
// previous status from the buffered channel yet, it is replaced by the latest
// one. The scrape loop is the only sender, so the second send can not block.
func publishLatest(ch chan vo.Status, status vo.Status) {
	select {
	case ch <- status:
	default:
		select {
		case <-ch:
		default:
		}
		ch <- status
	}
}

func perSecond(count, seconds int64) float64 {
	if seconds <= 0 {
		return 0
	}
	return float64(count) / float64(seconds)
}

func formatSpeed(speed float64) string {
	return strconv.FormatFloat(speed, 'f', 1, 64) + "/s"
}

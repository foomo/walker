package ci

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
)

const (
	defaultGroup = "default"
	maxBodyBytes = 32 << 20
	// maxImageBytes is far more than any image header needs
	maxImageBytes = 1 << 20
)

type ValidateOptions struct {
	// Group applies to every target; empty takes it from the response header
	// GroupHeader, then "default"
	Group string
	// Groups are the groups of single targets, keyed by the target as passed to
	// ValidatePages; they win over Group
	Groups      map[string]string
	GroupHeader string
	Agent       string
	Headers     http.Header
	Timeout     time.Duration
	// Insecure turns TLS verification off
	Insecure    bool
	Concurrency int
	// Checks are the site checks that run on every response and every page, nil
	// for none. Their probes are fetched after the targets.
	Checks *sitecheck.Rules
	// BaseURL is what probes that are paths are joined to; the targets are
	// resolved by the caller (ResolvePaths)
	BaseURL string
	// Renderer loads pages in a browser for the rendered rules, nil if there is
	// none: those rules then fail instead of passing unchecked
	Renderer Renderer
	// Auditor runs Lighthouse for the web-vitals rules, nil if there is none:
	// those rules then fail instead of passing unchecked
	Auditor Auditor
	// Client replaces the http client, Timeout and Insecure do not apply then
	Client *http.Client
}

// ValidatePages validates every target, an http(s) url or a file, against
// root, which may be nil if only the checks run. The results have the order of
// the targets, the probes of the checks come last. A done ctx fails the requests
// that are still to come.
func ValidatePages(ctx context.Context, root *semanticshape.Root, targets []string, opts ValidateOptions) []PageResult {
	var probes []string
	if opts.Checks != nil {
		for _, probe := range opts.Checks.Probes {
			probe = ResolveProbe(opts.BaseURL, probe)
			if !slices.Contains(targets, probe) && !slices.Contains(probes, probe) {
				probes = append(probes, probe)
			}
		}
	}
	return newSession(opts).fetchAll(ctx, root, targets, probes)
}

// Probes fetches urls for the response checks only: any status will do, the
// body is read for the rules that judge a robots.txt or a sitemap. Checks may
// be nil.
func Probes(ctx context.Context, urls []string, opts ValidateOptions) []PageResult {
	return newSession(opts).fetchAll(ctx, nil, nil, urls)
}

func (s *session) fetchAll(ctx context.Context, root *semanticshape.Root, targets, probes []string) []PageResult {
	all := append(slices.Clone(targets), probes...)
	results := make([]PageResult, len(all))
	sitemaps := &sitemapCache{}
	robots := sitecheck.NewRobotsCache(s.fetchRobots, 0)
	forEach(s.opts.Concurrency, all, func(i int, target string) {
		if i >= len(targets) {
			results[i] = s.probeURL(ctx, target, sitemaps)
			return
		}
		results[i] = s.validatePage(ctx, root, target, robots)
	})
	s.checkAcrossPages(ctx, results)
	return results
}

type loaded struct {
	body   []byte
	status int
	// group is the value of the group header, empty for files
	group string
	// evidence and finalURL are set for urls, once the server answered
	evidence *vo.ResponseEvidence
	finalURL *url.URL
	// errorBody is set when body is the html of an error page that a rule
	// asked for: the page is still an error
	errorBody bool
}

func isHTTP(target string) bool {
	return strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://")
}

func (s *session) validatePage(ctx context.Context, root *semanticshape.Root, target string, robots *sitecheck.RobotsCache) PageResult {
	opts := s.opts
	res := PageResult{URL: target}
	var (
		page loaded
		err  error
	)
	if isHTTP(target) {
		page, err = s.fetch(ctx, target)
	} else {
		page.body, err = os.ReadFile(target)
	}
	res.Status = page.status
	if page.evidence != nil {
		outcome := opts.Checks.CheckResponse(*page.evidence, sitecheck.KindPage)
		res.Checks, res.Ran = outcome.Findings, outcome.Ran
		res.Hosts = opts.Checks.HostsOf(page.evidence, nil, nil)
	}
	if opts.Checks != nil && page.evidence != nil && len(page.evidence.Hops) > 1 && opts.Checks.WantsRedirectBodies() {
		s.checkRedirectBody(ctx, target, &res, robots)
	}
	if err != nil {
		res.State, res.Reason = StateError, err.Error()
		if page.errorBody && page.finalURL != nil {
			if doc, errDoc := goquery.NewDocumentFromReader(bytes.NewReader(page.body)); errDoc == nil {
				pageURL := *page.finalURL
				pageURL.User = nil
				outcome := opts.Checks.CheckPage(ctx, doc, &pageURL, pageContext(page.status, page.evidence, robots))
				res.Checks = append(res.Checks, outcome.Findings...)
				res.Ran = mergeRan(res.Ran, outcome.Ran)
			}
		}
		return res
	}
	if opts.Checks != nil && page.finalURL != nil {
		if doc, errDoc := goquery.NewDocumentFromReader(bytes.NewReader(page.body)); errDoc == nil {
			pageURL := *page.finalURL
			pageURL.User = nil
			outcome := opts.Checks.CheckPage(ctx, doc, &pageURL, pageContext(page.status, page.evidence, robots))
			res.Checks = append(res.Checks, outcome.Findings...)
			res.Ran = mergeRan(res.Ran, outcome.Ran)
			res.Hosts = opts.Checks.HostsOf(page.evidence, doc, &pageURL)
			res.Subresources = opts.Checks.CollectSubresources(doc, &pageURL)
			res.LinkSets = opts.Checks.CollectLinkSets(doc, &pageURL)
			res.RefSets = opts.Checks.CollectRefs(doc, &pageURL)
			if requested, errParse := url.Parse(target); errParse == nil {
				res.CrossPage = opts.Checks.CollectCrossPage(doc, requested)
			}
		}
	}
	group := opts.Groups[target]
	if group == "" {
		group = opts.Group
	}
	if group == "" {
		group = page.group
	}
	if group == "" {
		group = defaultGroup
	}
	res.Group = group
	if root == nil {
		res.State = StateChecked
		return res
	}
	report, err := root.Validate(group, page.body)
	if err != nil {
		res.State, res.Reason = StateError, err.Error()
		return res
	}
	res.State, res.Report = StateValidated, report
	return res
}

func pageContext(status int, evidence *vo.ResponseEvidence, robots *sitecheck.RobotsCache) sitecheck.PageContext {
	pc := sitecheck.PageContext{Status: status, Evidence: evidence}
	if robots != nil {
		pc.Robots = robots.For
	}
	return pc
}

// checkRedirectBody judges the answer of a redirect itself, the body the
// client never sees, with the rules that ask for a 3xx page. It requests the
// target again without following the redirect.
func (s *session) checkRedirectBody(ctx context.Context, target string, res *PageResult, robots *sitecheck.RobotsCache) {
	if !isHTTP(target) {
		return
	}
	client := *s.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	once := &session{opts: s.opts, client: &client}
	resp, err := once.get(ctx, target)
	if err != nil {
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 300 || resp.StatusCode > 399 || !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "html") {
		return
	}
	body, err := readBody(resp.Body)
	if err != nil {
		return
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return
	}
	pageURL := *resp.Request.URL
	pageURL.User = nil
	checks := s.opts.Checks
	evidence := sitecheck.BuildEvidence(resp, checks.HeaderNames())
	outcome := checks.CheckPage(ctx, doc, &pageURL, pageContext(resp.StatusCode, evidence, robots))
	res.Checks = append(res.Checks, outcome.Findings...)
	res.Ran = mergeRan(res.Ran, outcome.Ran)
}

// probeURL fetches a url for the response checks only: any status will do. The
// body is read for the rules that judge a robots.txt or a sitemap; a body that
// cannot be read whole is an error, those rules do not judge half a file.
func (s *session) probeURL(ctx context.Context, target string, sitemaps *sitemapCache) PageResult {
	res := PageResult{URL: target, Probe: true}
	resp, err := s.get(ctx, target)
	if err != nil {
		res.State, res.Reason = StateError, err.Error()
		return res
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := readBody(resp.Body)
	res.Status = resp.StatusCode
	res.State = StateChecked
	if err != nil {
		res.State, res.Reason = StateError, err.Error()
	}
	checks := s.opts.Checks
	if checks == nil {
		return res
	}
	evidence := sitecheck.BuildEvidence(resp, checks.HeaderNames())
	outcome := checks.CheckResponse(*evidence, sitecheck.KindProbe)
	res.Checks, res.Ran = outcome.Findings, outcome.Ran
	res.Hosts = checks.HostsOf(evidence, nil, nil)
	if err != nil {
		return res
	}
	if hops := evidence.Hops; len(hops) == 1 {
		outcome := checks.CheckRobotsFile(body, hops[0])
		res.Checks = append(res.Checks, outcome.Findings...)
		res.Ran = mergeRan(res.Ran, outcome.Ran)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return res
	}
	fetch := func(ctx context.Context, u string) ([]byte, error) { return sitemaps.load(ctx, s, u) }
	if checks.HasSitemapRules() {
		outcome := checks.CheckSitemap(ctx, body, resp.Request.URL, fetch)
		res.Checks = append(res.Checks, outcome.Findings...)
		res.Ran = mergeRan(res.Ran, outcome.Ran)
	}
	res.Sitemaps = checks.CollectSitemaps(ctx, body, resp.Request.URL, fetch)
	return res
}

// sitemapCache loads each sitemap of an index once per run, however many rules
// and probes name it.
type sitemapCache struct {
	mu     sync.Mutex
	loaded map[string]*loadedSitemap
}

type loadedSitemap struct {
	once sync.Once
	body []byte
	err  error
}

func (c *sitemapCache) load(ctx context.Context, s *session, target string) ([]byte, error) {
	c.mu.Lock()
	if c.loaded == nil {
		c.loaded = map[string]*loadedSitemap{}
	}
	entry := c.loaded[target]
	if entry == nil {
		entry = &loadedSitemap{}
		c.loaded[target] = entry
	}
	c.mu.Unlock()
	entry.once.Do(func() {
		resp, err := s.get(ctx, target)
		if err != nil {
			entry.err = err
			return
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			entry.err = fmt.Errorf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
			return
		}
		entry.body, entry.err = readBody(resp.Body)
	})
	return entry.body, entry.err
}

func (s *session) fetch(ctx context.Context, target string) (loaded, error) {
	opts := s.opts
	resp, err := s.get(ctx, target)
	if err != nil {
		return loaded{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	page := loaded{status: resp.StatusCode}
	if opts.Checks != nil {
		page.evidence = sitecheck.BuildEvidence(resp, opts.Checks.HeaderNames())
		page.finalURL = resp.Request.URL
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		if opts.Checks != nil && opts.Checks.WantsStatus(resp.StatusCode) && strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "html") {
			if body, errRead := readBody(resp.Body); errRead == nil {
				page.body, page.errorBody = body, true
			}
		}
		return page, fmt.Errorf("the page returned %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.Contains(strings.ToLower(ct), "html") {
		return page, fmt.Errorf("the page is not html, its content type is %q", ct)
	}
	if opts.GroupHeader != "" {
		page.group = resp.Header.Get(opts.GroupHeader)
		if strings.HasSuffix(page.group, "/") {
			page.group += "index"
		}
	}
	page.body, err = io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return page, err
	}
	if len(page.body) > maxBodyBytes {
		return page, fmt.Errorf("the page is larger than %d MiB", maxBodyBytes>>20)
	}
	return page, nil
}

func readBody(r io.Reader) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, maxBodyBytes))
}

// mergeRan appends the ids of more that are not in ran yet
func mergeRan(ran, more []string) []string {
	for _, id := range more {
		if !slices.Contains(ran, id) {
			ran = append(ran, id)
		}
	}
	return ran
}

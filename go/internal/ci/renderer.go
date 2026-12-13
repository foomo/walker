package ci

import (
	"bytes"
	"context"
	"net/http"
	"slices"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
)

// Renderer loads a page in a browser, scripts included, and returns its html
// once they ran. The header carries the user agent and the request headers.
type Renderer interface {
	Render(ctx context.Context, target string, header http.Header) ([]byte, error)
}

// loadedPage says whether a result is a page of the site that answered, so the
// rules that fetch pages again have something to look at.
func loadedPage(r PageResult) bool {
	return !r.Probe && (r.State == StateValidated || r.State == StateChecked)
}

func loadedURLs(results []PageResult) (urls []string, byPage map[string]int) {
	byPage = map[string]int{}
	for i, r := range results {
		if _, ok := byPage[r.URL]; !ok {
			byPage[r.URL] = i
			if loadedPage(r) {
				urls = append(urls, r.URL)
			}
		}
	}
	return urls, byPage
}

func addFindings(res *PageResult, rule string, findings ...vo.CheckFinding) {
	res.Checks = append(res.Checks, findings...)
	if !slices.Contains(res.Ran, rule) {
		res.Ran = append(res.Ran, rule)
	}
}

// checkLinkedFrom judges the pages by the links of the pages of the run
func checkLinkedFrom(rules *sitecheck.Rules, results []PageResult) {
	var pages []sitecheck.PageLinks
	byPage := map[string]int{}
	for i, r := range results {
		if _, ok := byPage[r.URL]; !ok && loadedPage(r) {
			byPage[r.URL] = i
			pages = append(pages, sitecheck.PageLinks{Page: r.URL, Sets: r.LinkSets})
		}
	}
	for page, outcome := range rules.CheckLinkedFrom(pages) {
		res := &results[byPage[page]]
		res.Checks = append(res.Checks, outcome.Findings...)
		res.Ran = mergeRan(res.Ran, outcome.Ran)
	}
}

// checkRefs compares the urls the pages name with each other and with the
// sitemaps of the probes
func checkRefs(rules *sitecheck.Rules, results []PageResult) {
	var pages []sitecheck.PageRefSets
	var sets []vo.SitemapSet
	byURL := map[string]int{}
	seen := map[string]bool{}
	for i, r := range results {
		if _, ok := byURL[r.URL]; !ok {
			byURL[r.URL] = i
		}
		if loadedPage(r) && !seen[r.URL] {
			seen[r.URL] = true
			pages = append(pages, sitecheck.PageRefSets{Page: r.URL, Sets: r.RefSets})
		}
		sets = append(sets, r.Sitemaps...)
	}
	for _, outcomes := range []map[string]sitecheck.Outcome{
		rules.CheckReciprocal(pages),
		rules.CheckSitemapCoverage(pages, sets),
		rules.CheckSitemapAgree(pages, sets),
	} {
		for subject, outcome := range outcomes {
			i, ok := byURL[subject]
			if !ok {
				continue
			}
			results[i].Checks = append(results[i].Checks, outcome.Findings...)
			results[i].Ran = mergeRan(results[i].Ran, outcome.Ran)
		}
	}
}

// checkClickDepth counts the clicks from the start pages of the crawl to the
// pages the rules judge
func checkClickDepth(rules *sitecheck.Rules, results []PageResult) {
	var pages []sitecheck.PageLinks
	var starts []string
	byPage := map[string]int{}
	for i, r := range results {
		if r.Start {
			starts = append(starts, r.URL)
		}
		if _, ok := byPage[r.URL]; !ok && !r.Probe && r.Status == http.StatusOK {
			byPage[r.URL] = i
			pages = append(pages, sitecheck.PageLinks{Page: r.URL, Sets: r.LinkSets})
		}
	}
	for page, outcome := range rules.CheckClickDepth(pages, starts) {
		res := &results[byPage[page]]
		res.Checks = append(res.Checks, outcome.Findings...)
		res.Ran = mergeRan(res.Ran, outcome.Ran)
	}
}

// checkParity requests the selected pages again as each variant of the rule and
// compares the responses with the default request.
func (s *session) checkParity(ctx context.Context, results []PageResult) {
	urls, byPage := loadedURLs(results)
	targets := s.opts.Checks.SelectPages(sitecheck.RuleTypeParity, urls)
	if len(targets) == 0 {
		return
	}
	type request struct {
		target   int
		baseline bool
		name     string
		header   http.Header
	}
	var requests []request
	for i, t := range targets {
		requests = append(requests, request{target: i, baseline: true})
		for _, v := range t.Variants() {
			requests = append(requests, request{target: i, name: v.Name, header: v.Header()})
		}
	}
	responses := make([]sitecheck.VariantResponse, len(requests))
	forEach(s.opts.Concurrency, requests, func(i int, r request) {
		responses[i] = s.fetchVariant(ctx, targets[r.target].URL, r.header)
	})
	baselines := make([]sitecheck.VariantResponse, len(targets))
	variants := make([]map[string]sitecheck.VariantResponse, len(targets))
	for i, r := range requests {
		if r.baseline {
			baselines[r.target], variants[r.target] = responses[i], map[string]sitecheck.VariantResponse{}
			continue
		}
		variants[r.target][r.name] = responses[i]
	}
	for i, t := range targets {
		res := &results[byPage[t.URL]]
		if err := baselines[i].Err; err != nil {
			addFindings(res, t.Rule, t.Failed("default request", err))
			continue
		}
		addFindings(res, t.Rule, t.CheckParity(baselines[i], variants[i])...)
	}
}

func (s *session) fetchVariant(ctx context.Context, target string, header http.Header) sitecheck.VariantResponse {
	resp, err := s.getWith(ctx, target, header)
	if err != nil {
		return sitecheck.VariantResponse{Err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := readBody(resp.Body)
	return sitecheck.VariantResponse{Status: resp.StatusCode, Body: body, Err: err}
}

// Why a rule cannot run: what it needs was not passed to the run.
const (
	noRenderer = "the rule compares the raw html with the rendered page, which takes a browser (--chrome)"
	noConsole  = "the rule reads the browser console, which takes Chrome (--chrome); Lightpanda does not log it"
	noAuditor  = "the rule measures with Lighthouse, which takes --lighthouse"
)

// failUnavailable fails each rule of the targets once, on its first page: a
// rule that cannot run must not pass unchecked.
func failUnavailable(results []PageResult, byPage map[string]int, targets []sitecheck.PageTarget, why string) {
	reported := map[string]bool{}
	for _, t := range targets {
		if !reported[t.Rule] {
			reported[t.Rule] = true
			addFindings(&results[byPage[t.URL]], t.Rule, t.Unavailable(why))
		}
	}
}

// distinctURLs are the urls of the targets, each once, in their order, and
// where each is in that list
func distinctURLs(targets []sitecheck.PageTarget) (urls []string, index map[string]int) {
	index = map[string]int{}
	for _, t := range targets {
		if _, ok := index[t.URL]; !ok {
			index[t.URL] = len(urls)
			urls = append(urls, t.URL)
		}
	}
	return urls, index
}

// checkRendered loads the selected pages in the browser and compares the values
// of the rule's sources with those of the raw html. Without a browser each
// rendered rule fails once, on its first page.
func (s *session) checkRendered(ctx context.Context, results []PageResult) {
	urls, byPage := loadedURLs(results)
	targets := s.opts.Checks.SelectPages(sitecheck.RuleTypeRendered, urls)
	if len(targets) == 0 {
		return
	}
	if s.opts.Renderer == nil {
		failUnavailable(results, byPage, targets, noRenderer)
		return
	}
	type pair struct {
		raw, rendered *goquery.Document
		err           error
	}
	header := s.browserHeader(true)
	load := func(u string) pair {
		raw := s.fetchVariant(ctx, u, nil)
		if raw.Err != nil {
			return pair{err: raw.Err}
		}
		rendered, err := s.opts.Renderer.Render(ctx, u, header)
		if err != nil {
			return pair{err: err}
		}
		rawDoc, err := goquery.NewDocumentFromReader(bytes.NewReader(raw.Body))
		if err != nil {
			return pair{err: err}
		}
		renderedDoc, err := goquery.NewDocumentFromReader(bytes.NewReader(rendered))
		return pair{raw: rawDoc, rendered: renderedDoc, err: err}
	}
	distinct, index := distinctURLs(targets)
	pairs := make([]pair, len(distinct))
	forEach(s.opts.Concurrency, distinct, func(i int, u string) { pairs[i] = load(u) })
	for _, t := range targets {
		p, res := pairs[index[t.URL]], &results[byPage[t.URL]]
		if p.err != nil {
			addFindings(res, t.Rule, t.Failed("rendered page", p.err))
			continue
		}
		addFindings(res, t.Rule, t.CheckRendered(p.raw, p.rendered)...)
	}
}

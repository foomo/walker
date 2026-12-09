package ci

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"sync"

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
func checkParity(rules *sitecheck.Rules, results []PageResult, opts ValidateOptions) {
	urls, byPage := loadedURLs(results)
	targets := rules.SelectPages("parity", urls)
	if len(targets) == 0 {
		return
	}
	type outcome struct {
		baseline sitecheck.VariantResponse
		variants map[string]sitecheck.VariantResponse
	}
	client := opts.httpClient()
	outcomes := make([]outcome, len(targets))
	sem := make(chan struct{}, opts.Concurrency)
	var wg sync.WaitGroup
	for i, t := range targets {
		outcomes[i].variants = map[string]sitecheck.VariantResponse{}
		var mu sync.Mutex
		fetchInto := func(name string, header http.Header) {
			sem <- struct{}{}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				resp := fetchVariant(client, t.URL, opts, header)
				mu.Lock()
				defer mu.Unlock()
				if name == "" {
					outcomes[i].baseline = resp
				} else {
					outcomes[i].variants[name] = resp
				}
			}()
		}
		fetchInto("", nil)
		for _, v := range t.Variants() {
			fetchInto(v.Name, v.Header())
		}
	}
	wg.Wait()
	for i, t := range targets {
		res := &results[byPage[t.URL]]
		if err := outcomes[i].baseline.Err; err != nil {
			addFindings(res, t.Rule, t.Failed("default request", err))
			continue
		}
		addFindings(res, t.Rule, t.CheckParity(outcomes[i].baseline, outcomes[i].variants)...)
	}
}

func fetchVariant(client *http.Client, target string, opts ValidateOptions, header http.Header) sitecheck.VariantResponse {
	resp, err := getWith(client, target, opts, header)
	if err != nil {
		return sitecheck.VariantResponse{Err: err}
	}
	defer resp.Body.Close()
	body, err := readBody(resp.Body)
	return sitecheck.VariantResponse{Status: resp.StatusCode, Body: body, Err: err}
}

var errNoRenderer = errors.New("the rule compares the raw html with the rendered page, which takes a browser (--chrome)")

// checkRendered loads the selected pages in the browser and compares the values
// of the rule's sources with those of the raw html. Without a browser each
// rendered rule fails once, on its first page.
func checkRendered(rules *sitecheck.Rules, results []PageResult, opts ValidateOptions) {
	urls, byPage := loadedURLs(results)
	targets := rules.SelectPages("rendered", urls)
	if len(targets) == 0 {
		return
	}
	if opts.Renderer == nil {
		reported := map[string]bool{}
		for _, t := range targets {
			if !reported[t.Rule] {
				reported[t.Rule] = true
				addFindings(&results[byPage[t.URL]], t.Rule, t.Unavailable(errNoRenderer.Error()))
			}
		}
		return
	}
	client := opts.httpClient()
	type pair struct {
		raw, rendered *goquery.Document
		err           error
	}
	pairs := map[string]*pair{}
	var distinct []string
	for _, t := range targets {
		if pairs[t.URL] == nil {
			pairs[t.URL] = &pair{}
			distinct = append(distinct, t.URL)
		}
	}
	header := http.Header{"User-Agent": {opts.Agent}}
	for k, v := range opts.Headers {
		header[http.CanonicalHeaderKey(k)] = v
	}
	sem := make(chan struct{}, opts.Concurrency)
	var wg sync.WaitGroup
	for _, u := range distinct {
		p := pairs[u]
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			raw := fetchVariant(client, u, opts, nil)
			if p.err = raw.Err; p.err != nil {
				return
			}
			rendered, err := opts.Renderer.Render(contextOf(opts), u, header)
			if p.err = err; err != nil {
				return
			}
			if p.raw, p.err = goquery.NewDocumentFromReader(bytes.NewReader(raw.Body)); p.err != nil {
				return
			}
			p.rendered, p.err = goquery.NewDocumentFromReader(bytes.NewReader(rendered))
		}()
	}
	wg.Wait()
	for _, t := range targets {
		p, res := pairs[t.URL], &results[byPage[t.URL]]
		if p.err != nil {
			addFindings(res, t.Rule, t.Failed("rendered page", p.err))
			continue
		}
		addFindings(res, t.Rule, t.CheckRendered(p.raw, p.rendered)...)
	}
}

func contextOf(opts ValidateOptions) context.Context {
	if opts.Context != nil {
		return opts.Context
	}
	return context.Background()
}

func readBody(r io.Reader) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, maxBodyBytes))
}

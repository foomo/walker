package ci

import (
	"net/http"
	"slices"
	"sync"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
)

// checkAcrossPages runs the rules that need more than one page, once all pages
// are loaded: the subresource rules fetch what the pages reference, and their
// findings go to the page that referenced the url. Checks may be nil.
func checkAcrossPages(rules *sitecheck.Rules, results []PageResult, opts ValidateOptions) {
	if rules == nil {
		return
	}
	checkCrossPage(rules, results)
	checkSubresources(rules, results, opts.withDefaults())
}

// checkCrossPage compares the pages of each entity, the findings go to the
// page that differs
func checkCrossPage(rules *sitecheck.Rules, results []PageResult) {
	var pages []sitecheck.PageValues
	byPage := map[string]int{}
	for i, r := range results {
		if _, ok := byPage[r.URL]; !ok {
			byPage[r.URL] = i
			if len(r.CrossPage) > 0 {
				pages = append(pages, sitecheck.PageValues{Page: r.URL, Values: r.CrossPage})
			}
		}
	}
	for page, outcome := range rules.CheckCrossPage(pages) {
		res := &results[byPage[page]]
		res.Checks = append(res.Checks, outcome.Findings...)
		res.Ran = mergeRan(res.Ran, outcome.Ran)
	}
}

type fetched struct {
	evidence *vo.ResponseEvidence
	err      error
}

func checkSubresources(rules *sitecheck.Rules, results []PageResult, opts ValidateOptions) {
	var pages []sitecheck.PageRefs
	byPage := map[string]int{}
	for i, r := range results {
		if _, ok := byPage[r.URL]; !ok {
			byPage[r.URL] = i
		}
		if len(r.Subresources) > 0 {
			pages = append(pages, sitecheck.PageRefs{Page: r.URL, Refs: r.Subresources})
		}
	}
	targets := rules.SelectSubresources(pages)
	if len(targets) == 0 {
		return
	}

	responses := map[string]*fetched{}
	var jobs []sitecheck.SubresourceTarget
	for _, t := range targets {
		if key := t.FetchKey(); responses[key] == nil {
			responses[key] = &fetched{}
			jobs = append(jobs, t)
		}
	}
	client, names := opts.httpClient(), rules.HeaderNames()
	sem := make(chan struct{}, opts.Concurrency)
	var wg sync.WaitGroup
	for _, t := range jobs {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			responses[t.FetchKey()].evidence, responses[t.FetchKey()].err = fetchEvidence(client, t.URL, t.Headers, names, opts)
		}()
	}
	wg.Wait()

	for _, t := range targets {
		res := &results[byPage[t.Source]]
		resp := responses[t.FetchKey()]
		if resp.err != nil {
			res.Checks = append(res.Checks, t.Failed(resp.err))
		} else {
			res.Checks = append(res.Checks, t.CheckSubresource(*resp.evidence)...)
		}
		if !slices.Contains(res.Ran, t.Rule) {
			res.Ran = append(res.Ran, t.Rule)
		}
	}
}

// fetchEvidence requests a url and keeps what the rules read of the response.
// The body is not read, it is closed right away.
func fetchEvidence(client *http.Client, target string, headers http.Header, names []string, opts ValidateOptions) (*vo.ResponseEvidence, error) {
	resp, err := getWith(client, target, opts, headers)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return sitecheck.BuildEvidence(resp, names), nil
}

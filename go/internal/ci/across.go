package ci

import (
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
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
	opts = opts.withDefaults()
	checkCrossPage(rules, results)
	checkLinkedFrom(rules, results)
	checkRefs(rules, results)
	checkClickDepth(rules, results)
	checkSubresources(rules, results, opts)
	checkParity(rules, results, opts)
	checkRendered(rules, results, opts)
	checkConsole(rules, results, opts)
	checkTTFB(rules, results, opts)
	checkVitals(rules, results, opts)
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
	body     []byte
	bodyErr  error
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
	var targets, robotsTargets []sitecheck.SubresourceTarget
	for _, t := range rules.SelectSubresources(pages) {
		if t.IsRobots() {
			robotsTargets = append(robotsTargets, t)
		} else {
			targets = append(targets, t)
		}
	}
	checkRobots(robotsTargets, results, byPage, opts)
	if len(targets) == 0 {
		return
	}

	responses := map[string]*fetched{}
	needsBody := map[string]bool{}
	var jobs []sitecheck.SubresourceTarget
	for _, t := range targets {
		key := t.FetchKey()
		if responses[key] == nil {
			responses[key] = &fetched{}
			jobs = append(jobs, t)
		}
		needsBody[key] = needsBody[key] || t.NeedsBody()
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
			key := t.FetchKey()
			resp := responses[key]
			resp.evidence, resp.body, resp.bodyErr, resp.err = fetchResponse(client, t.URL, t.Headers, names, needsBody[key], opts)
		}()
	}
	wg.Wait()

	for _, t := range targets {
		res := &results[byPage[t.Source]]
		resp := responses[t.FetchKey()]
		switch {
		case resp.err != nil:
			res.Checks = append(res.Checks, t.Failed(resp.err))
		case resp.bodyErr != nil && t.NeedsBody():
			res.Checks = append(res.Checks, t.Failed(resp.bodyErr))
		default:
			res.Checks = append(res.Checks, t.CheckSubresource(*resp.evidence, resp.body)...)
		}
		if !slices.Contains(res.Ran, t.Rule) {
			res.Ran = append(res.Ran, t.Rule)
		}
	}
}

// fetchResponse requests a url and keeps what the rules read of the response.
// The body is read only for a 2xx html, css or image response and only when a rule needs it,
// and a failure to read it is returned apart so the evidence stays usable.
func fetchResponse(client *http.Client, target string, headers http.Header, names []string, withBody bool, opts ValidateOptions) (evidence *vo.ResponseEvidence, body []byte, bodyErr, err error) {
	resp, err := getWith(client, target, opts, headers)
	if err != nil {
		return nil, nil, nil, err
	}
	defer resp.Body.Close()
	evidence = sitecheck.BuildEvidence(resp, names)
	if !withBody || resp.StatusCode < 200 || resp.StatusCode > 299 {
		return evidence, nil, nil, nil
	}
	contentType, limit := strings.ToLower(resp.Header.Get("Content-Type")), int64(maxBodyBytes)
	switch {
	case strings.Contains(contentType, "html"):
	case strings.Contains(contentType, "css"):
	case strings.HasPrefix(contentType, "image/"):
		limit = maxImageBytes
	default:
		return evidence, nil, nil, nil
	}
	body, bodyErr = io.ReadAll(io.LimitReader(resp.Body, limit))
	return evidence, body, bodyErr, nil
}

type robotsFile struct {
	robots *sitecheck.Robots
	err    error
}

// checkRobots reads the robots.txt of every host the targets are on, once, and
// judges the targets by it. A file that cannot be read is one finding per rule
// and host, on the page of the first target, and judges none of its urls.
func checkRobots(targets []sitecheck.SubresourceTarget, results []PageResult, byPage map[string]int, opts ValidateOptions) {
	files := map[string]*robotsFile{}
	var order []string
	for _, t := range targets {
		if key := robotsURL(t.URL); files[key] == nil {
			files[key] = &robotsFile{}
			order = append(order, key)
		}
	}
	client := opts.httpClient()
	sem := make(chan struct{}, opts.Concurrency)
	var wg sync.WaitGroup
	for _, key := range order {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			files[key].robots, files[key].err = fetchRobots(client, key, opts)
		}()
	}
	wg.Wait()

	reported := map[string]bool{}
	for _, t := range targets {
		key := robotsURL(t.URL)
		res := &results[byPage[t.Source]]
		if file := files[key]; file.err != nil {
			if id := t.Rule + " " + key; !reported[id] {
				reported[id] = true
				res.Checks = append(res.Checks, t.RobotsUnavailable(key, file.err))
			}
		} else {
			res.Checks = append(res.Checks, t.CheckRobots(file.robots)...)
		}
		if !slices.Contains(res.Ran, t.Rule) {
			res.Ran = append(res.Ran, t.Rule)
		}
	}
}

func robotsURL(target string) string {
	u, err := url.Parse(target)
	if err != nil {
		return target
	}
	return u.Scheme + "://" + u.Host + "/robots.txt"
}

func fetchRobots(client *http.Client, target string, opts ValidateOptions) (*sitecheck.Robots, error) {
	resp, err := getWith(client, target, opts, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, err
	}
	return sitecheck.ParseRobots(resp.StatusCode, body)
}

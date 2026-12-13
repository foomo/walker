package ci

import (
	"context"
	"io"
	"net/url"
	"slices"
	"strings"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
)

// checkAcrossPages runs the rules that need more than one page, once all pages
// are loaded: the subresource rules fetch what the pages reference, and their
// findings go to the page that referenced the url. The checks may be nil.
func (s *session) checkAcrossPages(ctx context.Context, results []PageResult) {
	rules := s.opts.Checks
	if rules == nil {
		return
	}
	checkCrossPage(rules, results)
	checkLinkedFrom(rules, results)
	checkRefs(rules, results)
	checkClickDepth(rules, results)
	s.checkSubresources(ctx, results)
	s.checkParity(ctx, results)
	s.checkRendered(ctx, results)
	s.checkConsole(ctx, results)
	s.checkTTFB(ctx, results)
	s.checkVitals(ctx, results)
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

// fetched is what the rules read of the response to a subresource request. A
// body that could not be read is kept apart, so the evidence stays usable.
type fetched struct {
	evidence *vo.ResponseEvidence
	body     []byte
	bodyErr  error
	err      error
}

func (s *session) checkSubresources(ctx context.Context, results []PageResult) {
	rules := s.opts.Checks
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
	s.checkRobots(ctx, robotsTargets, results, byPage)
	if len(targets) == 0 {
		return
	}

	index := map[string]int{}
	needsBody := map[string]bool{}
	var jobs []sitecheck.SubresourceTarget
	for _, t := range targets {
		key := t.FetchKey()
		if _, ok := index[key]; !ok {
			index[key] = len(jobs)
			jobs = append(jobs, t)
		}
		needsBody[key] = needsBody[key] || t.NeedsBody()
	}
	names := rules.HeaderNames()
	responses := make([]fetched, len(jobs))
	forEach(s.opts.Concurrency, jobs, func(i int, t sitecheck.SubresourceTarget) {
		responses[i] = s.fetchResponse(ctx, t, names, needsBody[t.FetchKey()])
	})

	for _, t := range targets {
		res := &results[byPage[t.Source]]
		resp := responses[index[t.FetchKey()]]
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

// fetchResponse requests the url of a target with its headers, names being the
// response headers to keep. The body is read only for a 2xx html, css or image
// response and only when a rule needs it.
func (s *session) fetchResponse(ctx context.Context, t sitecheck.SubresourceTarget, names []string, withBody bool) fetched {
	resp, err := s.getWith(ctx, t.URL, t.Headers)
	if err != nil {
		return fetched{err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	out := fetched{evidence: sitecheck.BuildEvidence(resp, names)}
	if !withBody || resp.StatusCode < 200 || resp.StatusCode > 299 {
		return out
	}
	contentType, limit := strings.ToLower(resp.Header.Get("Content-Type")), int64(maxBodyBytes)
	switch {
	case strings.Contains(contentType, "html"):
	case strings.Contains(contentType, "css"):
	case strings.HasPrefix(contentType, "image/"):
		limit = maxImageBytes
	default:
		return out
	}
	out.body, out.bodyErr = io.ReadAll(io.LimitReader(resp.Body, limit))
	return out
}

type robotsFile struct {
	robots *sitecheck.Robots
	err    error
}

// checkRobots reads the robots.txt of every host the targets are on, once, and
// judges the targets by it. A file that cannot be read is one finding per rule
// and host, on the page of the first target, and judges none of its urls.
func (s *session) checkRobots(ctx context.Context, targets []sitecheck.SubresourceTarget, results []PageResult, byPage map[string]int) {
	index := map[string]int{}
	var order []string
	for _, t := range targets {
		key := robotsURL(t.URL)
		if _, ok := index[key]; !ok {
			index[key] = len(order)
			order = append(order, key)
		}
	}
	files := make([]robotsFile, len(order))
	forEach(s.opts.Concurrency, order, func(i int, key string) {
		files[i].robots, files[i].err = s.fetchRobots(ctx, key)
	})

	reported := map[string]bool{}
	for _, t := range targets {
		key := robotsURL(t.URL)
		res := &results[byPage[t.Source]]
		if file := files[index[key]]; file.err != nil {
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

func (s *session) fetchRobots(ctx context.Context, target string) (*sitecheck.Robots, error) {
	resp, err := s.get(ctx, target)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := readBody(resp.Body)
	if err != nil {
		return nil, err
	}
	return sitecheck.ParseRobots(resp.StatusCode, body)
}

package ci

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
)

// checkTTFB requests each selected page a number of times, one after the other
// so the requests do not slow each other down, and judges a percentile of the
// time to the response headers.
func (s *session) checkTTFB(ctx context.Context, results []PageResult) {
	urls, byPage := loadedURLs(results)
	targets := s.opts.Checks.SelectPages(sitecheck.RuleTypeTTFB, urls)
	if len(targets) == 0 {
		return
	}
	// the client is shared with the phases before: a connection they left idle
	// would make the first request faster than the others
	s.client.CloseIdleConnections()
	for _, t := range targets {
		res := &results[byPage[t.URL]]
		requests, warmup := t.TTFBPlan()
		samples, err := s.measureTTFB(ctx, t.URL, warmup+requests)
		if err != nil {
			addFindings(res, t.Rule, t.Failed("ttfb", err))
			continue
		}
		samples = samples[warmup:]
		if res.Vitals == nil {
			res.Vitals = &vo.WebVitals{}
		}
		p := t.TTFBPercentile()
		res.Vitals.TTFB, res.Vitals.TTFBPercentile, res.Vitals.TTFBRequests = sitecheck.Percentile(samples, p), p, len(samples)
		addFindings(res, t.Rule, t.CheckTTFB(samples)...)
	}
}

// measureTTFB times n requests, each on a fresh connection, from before the
// request to the response headers of the final response, redirects included.
func (s *session) measureTTFB(ctx context.Context, target string, n int) ([]time.Duration, error) {
	samples := make([]time.Duration, 0, n)
	for range n {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		req, err := s.newRequest(ctx, target, nil)
		if err != nil {
			return nil, err
		}
		req.Close = true
		start := time.Now()
		resp, err := s.client.Do(req)
		took := time.Since(start)
		if err != nil {
			return nil, err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyBytes))
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return nil, fmt.Errorf("status %d", resp.StatusCode)
		}
		samples = append(samples, took)
	}
	return samples, nil
}

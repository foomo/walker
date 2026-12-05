package ci

import (
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
)

// checkTTFB requests each selected page a number of times, one after the other
// so the requests do not slow each other down, and judges a percentile of the
// time to the response headers.
func checkTTFB(rules *sitecheck.Rules, results []PageResult, opts ValidateOptions) {
	urls, byPage := loadedURLs(results)
	targets := rules.SelectPages("ttfb", urls)
	if len(targets) == 0 {
		return
	}
	client := opts.httpClient()
	for _, t := range targets {
		res := &results[byPage[t.URL]]
		requests, warmup := t.TTFBPlan()
		samples, err := measureTTFB(client, t.URL, opts, warmup+requests)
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
func measureTTFB(client *http.Client, target string, opts ValidateOptions, n int) ([]time.Duration, error) {
	ctx := contextOf(opts)
	samples := make([]time.Duration, 0, n)
	for range n {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		req, err := newRequest(target, opts, nil)
		if err != nil {
			return nil, err
		}
		req.Close = true
		start := time.Now()
		resp, err := client.Do(req)
		took := time.Since(start)
		if err != nil {
			return nil, err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyBytes))
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return nil, fmt.Errorf("status %d", resp.StatusCode)
		}
		samples = append(samples, took)
	}
	return samples, nil
}

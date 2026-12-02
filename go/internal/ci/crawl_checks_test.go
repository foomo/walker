package ci

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/foomo/walker/go/internal/demoshop"
	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFromStatusCarriesTheChecks(t *testing.T) {
	check := []vo.CheckFinding{{Rule: "hsts", Level: vo.ValidationLevelError, URL: "https://x/", Message: "m"}}
	st := vo.Status{Results: map[string]vo.ScrapeResult{
		"https://x/":        {TargetURL: "https://x/", Code: 200, Group: "index", ContentType: "text/html", ValidationReport: report(10, 10), Checks: check},
		"https://x/nopage":  {TargetURL: "https://x/nopage", Code: 200, Group: "default", ContentType: "text/html; charset=utf-8", Checks: check},
		"https://x/app.css": {TargetURL: "https://x/app.css", Code: 200, Group: "default", ContentType: "text/css", Checks: check},
		"https://x/gone":    {TargetURL: "https://x/gone", Code: 404, Group: "default", Checks: check},
	}}
	got := byURL(FromStatus(st, []string{"https://x/"}))

	assert.Equal(t, StateValidated, got["https://x/"].State)
	assert.Equal(t, check, got["https://x/"].Checks)

	assert.Equal(t, StateChecked, got["https://x/nopage"].State, "html without a shape root is checked")
	assert.Equal(t, check, got["https://x/nopage"].Checks)

	assert.Equal(t, StateSkipped, got["https://x/app.css"].State)
	assert.Equal(t, "not html", got["https://x/app.css"].Reason)
	assert.Equal(t, check, got["https://x/app.css"].Checks, "the response of an asset is checked too")

	assert.Equal(t, StateSkipped, got["https://x/gone"].State)
	assert.Equal(t, check, got["https://x/gone"].Checks)
}

func TestCrawlWithLoadedChecksAndNoShapes(t *testing.T) {
	srv := demoServer(t)
	conf := demoConf(srv.URL)
	conf.ShapeRoot = ""
	checks := loadChecks(t, "rules:\n  - id: needs-header\n    type: header\n    name: X-Missing\n    count: 1\n")
	results, truncated, err := Crawl(context.Background(), conf, CrawlOptions{Checks: checks})
	require.NoError(t, err)
	assert.False(t, truncated)
	index := byURL(results)[srv.URL+"/"]
	assert.Equal(t, StateChecked, index.State, index.Reason)
	assert.Equal(t, []string{"needs-header"}, ruleIDs(index))
}

func TestCrawlWithALoadedShapeRoot(t *testing.T) {
	srv := demoServer(t)
	conf := demoConf(srv.URL)
	conf.ShapeRoot = ""
	results, _, err := Crawl(context.Background(), conf, CrawlOptions{ShapeRoot: loadRoot(t, demoshop.ShapesDir())})
	require.NoError(t, err)
	assert.Equal(t, StateValidated, byURL(results)[srv.URL+"/"].State)
}

func TestCrawlStopsWhenTheContextIsDone(t *testing.T) {
	url := slowDemoServer(t, 50*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, err := Crawl(ctx, demoConf(url), CrawlOptions{PollEvery: 10 * time.Millisecond})
	require.Error(t, err)
	assert.True(t, errors.Is(err, context.DeadlineExceeded), err)
	assert.Less(t, time.Since(start), 2*time.Second)
}

func TestCrawlFetchesTheProbesOnce(t *testing.T) {
	srv := demoServer(t)
	conf := demoConf(srv.URL)
	checks := loadChecks(t, "probes:\n  - "+srv.URL+"/gone\n  - "+srv.URL+"/\nrules:\n  - id: a\n    type: status\n    expect: 200\n    when: {kind: probe}\n")
	results, _, err := Crawl(context.Background(), conf, CrawlOptions{Checks: checks})
	require.NoError(t, err)

	byKey := byURL(results)
	gone := byKey[srv.URL+"/gone"]
	assert.True(t, gone.Probe)
	assert.Equal(t, StateChecked, gone.State, gone.Reason)
	assert.Equal(t, []string{"a"}, ruleIDs(gone), "the probe is a 404")

	index := byKey[srv.URL+"/"]
	assert.False(t, index.Probe, "a crawled page is not fetched again as a probe")
	count := 0
	for _, r := range results {
		if r.URL == srv.URL+"/" {
			count++
		}
	}
	assert.Equal(t, 1, count)
}

func TestFromStatusCarriesTheRulesThatRan(t *testing.T) {
	st := vo.Status{Results: map[string]vo.ScrapeResult{
		"https://x/": {TargetURL: "https://x/", Code: 200, Group: "index", ContentType: "text/html", RulesRun: []string{"hsts", "mixed"}},
	}}
	assert.Equal(t, []string{"hsts", "mixed"}, FromStatus(st, nil)[0].Ran)
}

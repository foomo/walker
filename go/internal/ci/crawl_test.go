package ci

import (
	"context"
	"net/http"
	"runtime"
	"testing"
	"time"

	"github.com/foomo/walker/go/internal/config"
	"github.com/foomo/walker/go/internal/demoshop"
	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func byURL(results []PageResult) map[string]PageResult {
	m := map[string]PageResult{}
	for _, r := range results {
		m[r.URL] = r
	}
	return m
}

func TestFromStatus(t *testing.T) {
	st := vo.Status{Results: map[string]vo.ScrapeResult{
		"https://x/":          {TargetURL: "https://x/", Code: 200, Group: "index", ValidationReport: report(10, 10)},
		"https://x/gone":      {TargetURL: "https://x/gone", Code: 404, Group: "default"},
		"https://x/app.css":   {TargetURL: "https://x/app.css", Code: 200, Group: "default"},
		"https://x/ungrouped": {TargetURL: "https://x/ungrouped", Code: 200, Group: "default", ValidationError: "no shape for group \"default\" and no default"},
		"https://x/typo":      {TargetURL: "https://x/typo", Code: 200, Group: "prodcut", ValidationError: "no shape for group \"prodcut\" and no default"},
		"https://x/down":      {TargetURL: "https://x/down", Error: "connection refused", Group: "default"},
	}}
	got := byURL(FromStatus(st, []string{"https://x/"}))
	require.Len(t, got, 6)

	assert.Equal(t, StateValidated, got["https://x/"].State)
	assert.Equal(t, "index", got["https://x/"].Group)
	assert.NotNil(t, got["https://x/"].Report)

	assert.Equal(t, StateSkipped, got["https://x/gone"].State)
	assert.Equal(t, "HTTP 404", got["https://x/gone"].Reason)
	assert.Equal(t, 404, got["https://x/gone"].Status)

	assert.Equal(t, StateSkipped, got["https://x/app.css"].State)
	assert.Equal(t, "not html", got["https://x/app.css"].Reason)

	assert.Equal(t, StateSkipped, got["https://x/ungrouped"].State)
	assert.Contains(t, got["https://x/ungrouped"].Reason, "no shape")

	assert.Equal(t, StateError, got["https://x/typo"].State)
	assert.Contains(t, got["https://x/typo"].Reason, "prodcut")

	assert.Equal(t, StateSkipped, got["https://x/down"].State)
	assert.Equal(t, "connection refused", got["https://x/down"].Reason)
}

func TestFromStatusIsSortedByURL(t *testing.T) {
	st := vo.Status{Results: map[string]vo.ScrapeResult{
		"https://x/b": {TargetURL: "https://x/b", Code: 200, Group: "default", ValidationReport: report(1, 1)},
		"https://x/a": {TargetURL: "https://x/a", Code: 200, Group: "default", ValidationReport: report(1, 1)},
		"https://x/c": {TargetURL: "https://x/c", Code: 200, Group: "default", ValidationReport: report(1, 1)},
	}}
	got := FromStatus(st, nil)
	require.Len(t, got, 3)
	assert.Equal(t, []string{"https://x/a", "https://x/b", "https://x/c"}, []string{got[0].URL, got[1].URL, got[2].URL})
}

func TestFromStatusStartPages(t *testing.T) {
	tests := []struct {
		name   string
		result *vo.ScrapeResult
		reason string
	}{
		{"server error", &vo.ScrapeResult{TargetURL: "https://x/", Code: 500, Group: "default"}, "HTTP 500"},
		{"request error", &vo.ScrapeResult{TargetURL: "https://x/", Error: "connection refused"}, "connection refused"},
		{"never crawled", nil, "not crawled"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := vo.Status{Results: map[string]vo.ScrapeResult{}}
			if tt.result != nil {
				st.Results["https://x/"] = *tt.result
			}
			got := FromStatus(st, []string{"https://x/"})
			require.Len(t, got, 1)
			assert.Equal(t, "https://x/", got[0].URL)
			assert.Equal(t, StateError, got[0].State)
			assert.Contains(t, got[0].Reason, tt.reason)
		})
	}
}

func demoConf(baseURL string) *config.Config {
	return &config.Config{
		Target:       config.Target{BaseURL: baseURL, Paths: []string{"/"}},
		GroupHeader:  demoshop.GroupHeader,
		IgnoreRobots: true,
		Concurrency:  1,
		ShapeRoot:    demoshop.ShapesDir(),
	}
}

func slowDemoServer(t *testing.T, delay time.Duration) string {
	t.Helper()
	demo := demoHandler(t)
	return serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(delay)
		demo.ServeHTTP(w, r)
	})).URL
}

func TestCrawlDemoShop(t *testing.T) {
	srv := demoServer(t)
	results, truncated, err := Crawl(context.Background(), demoConf(srv.URL), CrawlOptions{})
	require.NoError(t, err)
	assert.False(t, truncated)
	require.Greater(t, len(results), 1)

	groups := map[string]bool{}
	for _, r := range results {
		assert.NotEqual(t, StateError, r.State, "%s: %s", r.URL, r.Reason)
		if r.State == StateValidated {
			groups[r.Group] = true
		}
	}
	assert.True(t, groups["index"], groups)
	assert.True(t, groups["product"], groups)
	assert.Equal(t, StateValidated, byURL(results)[srv.URL+"/"].State)
}

func TestCrawlMaxPages(t *testing.T) {
	url := slowDemoServer(t, 20*time.Millisecond)
	full, truncated, err := Crawl(context.Background(), demoConf(url), CrawlOptions{})
	require.NoError(t, err)
	require.False(t, truncated)
	require.Greater(t, len(full), 4)

	capped, truncated, err := Crawl(context.Background(), demoConf(url), CrawlOptions{MaxPages: 2, PollEvery: time.Millisecond})
	require.NoError(t, err)
	assert.True(t, truncated)
	assert.Less(t, len(capped), len(full))

	roomy, truncated, err := Crawl(context.Background(), demoConf(url), CrawlOptions{MaxPages: len(full) + 10, PollEvery: time.Millisecond})
	require.NoError(t, err)
	assert.False(t, truncated)
	assert.Len(t, roomy, len(full))
}

func TestCrawlStartFailureNeverPasses(t *testing.T) {
	results, truncated, err := Crawl(context.Background(), demoConf("http://127.0.0.1:1"), CrawlOptions{})
	if err != nil {
		return
	}
	require.NotEmpty(t, results)
	assert.Equal(t, StateError, results[0].State)
	run := Run{Results: results, Policy: Policy{FailOn: "error"}, Truncated: truncated}
	assert.Equal(t, 2, run.ExitCode())
}

func TestCrawlStopsTheWalker(t *testing.T) {
	before := runtime.NumGoroutine()
	srv := demoServer(t)
	_, _, err := Crawl(context.Background(), demoConf(srv.URL), CrawlOptions{})
	require.NoError(t, err)
	srv.Close()
	assert.Eventually(t, func() bool { return runtime.NumGoroutine() <= before+3 }, 3*time.Second, 50*time.Millisecond,
		"goroutines before %d, now %d", before, runtime.NumGoroutine())
}

func TestFromStatusGroupWithoutShapeFallsBackToDefault(t *testing.T) {
	fallback := report(10, 10)
	fallback.Shape = "/default"
	own := report(10, 10)
	own.Shape = "/groups/index"
	st := vo.Status{Results: map[string]vo.ScrapeResult{
		"https://x/typo":  {TargetURL: "https://x/typo", Code: 200, Group: "prodcut", ValidationReport: fallback},
		"https://x/plain": {TargetURL: "https://x/plain", Code: 200, Group: "default", ValidationReport: fallback},
		"https://x/index": {TargetURL: "https://x/index", Code: 200, Group: "index", ValidationReport: own},
	}}
	got := byURL(FromStatus(st, nil))
	assert.Equal(t, StateError, got["https://x/typo"].State)
	assert.Contains(t, got["https://x/typo"].Reason, "prodcut")
	assert.Nil(t, got["https://x/typo"].Report)
	assert.Equal(t, StateValidated, got["https://x/plain"].State)
	assert.Equal(t, StateValidated, got["https://x/index"].State)
}

type renameGroup struct{ http.ResponseWriter }

func (w renameGroup) WriteHeader(code int) {
	if h := w.Header(); h.Get(demoshop.GroupHeader) == "product" {
		h.Set(demoshop.GroupHeader, "prodcut")
	}
	w.ResponseWriter.WriteHeader(code)
}

func TestCrawlGroupTypoFailsDespiteDefaultShape(t *testing.T) {
	demo := demoHandler(t)
	srv := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		demo.ServeHTTP(renameGroup{w}, r)
	}))
	results, truncated, err := Crawl(context.Background(), demoConf(srv.URL), CrawlOptions{})
	require.NoError(t, err)
	typos := 0
	for _, r := range results {
		if r.Group == "prodcut" {
			typos++
			assert.Equal(t, StateError, r.State, r.URL)
		}
	}
	require.Greater(t, typos, 0)
	run := Run{Results: results, Policy: Policy{FailOn: "none"}, Truncated: truncated}
	assert.Equal(t, 2, run.ExitCode())
}

func TestIdleSchedule(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	for _, now := range []time.Time{
		time.Date(2026, 12, 1, 23, 59, 58, 0, berlin),
		time.Date(2026, 12, 1, 0, 0, 0, 0, berlin),
		time.Date(2026, 3, 29, 12, 30, 0, 0, berlin),
		time.Date(2026, 10, 25, 12, 30, 0, 0, berlin),
	} {
		interval, offset := idleSchedule(now)
		assert.Equal(t, 24*time.Hour, interval)
		y, m, d := now.Date()
		anchor := time.Date(y, m, d, 0, 0, 0, 0, now.Location()).Add(offset)
		assert.True(t, anchor.Equal(now), "the slot of %s must start now, it starts %s", now, anchor)
	}
}

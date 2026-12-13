package check_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/foomo/walker/go/check"
	"github.com/foomo/walker/go/internal/demoshop"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type call struct {
	url  string
	opts check.AuditOptions
}

type fakeAuditor struct {
	metrics check.Metrics
	err     error

	mu    sync.Mutex
	calls []call
}

func (f *fakeAuditor) Audit(_ context.Context, url string, opts check.AuditOptions) (check.Metrics, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call{url, opts})
	return f.metrics, f.err
}

func okPage(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body>ok</body></html>"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func specWith(t *testing.T, rules string) *check.Spec {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "checks.yaml"), []byte("rules:\n"+rules), 0o644))
	spec, err := check.Load(dir)
	require.NoError(t, err)
	return spec
}

const everyBudget = `  - id: vitals
    type: web-vitals
    sample: 1
    form-factor: desktop
    send-headers: true
    max-lcp: 2s
    max-lcp-worst: 2.5s
    max-fcp: 1s
    max-tbt: 100ms
    max-cls: 0.1
    min-score: 90
    max-task: 100ms
    lcp-element: {allow-tags: [img]}
    forbid-shift: [banner]
`

func TestPagesWebVitalsRoundTripsTheMetrics(t *testing.T) {
	srv := okPage(t)
	f := &fakeAuditor{metrics: check.Metrics{
		Version: "12.3.0", LCP: 3 * time.Second, FCP: 2 * time.Second, TBT: 400 * time.Millisecond, LongestTask: 300 * time.Millisecond,
		CLS: 0.2, Score: 50,
		LCPElement: &check.Element{Tag: "div", Selector: "body > div.hero", Snippet: "<div class=hero>"},
		Shifts:     []check.Element{{Tag: "div", Selector: "#promo-banner", Score: 0.2}},
	}}
	res, err := check.Pages(context.Background(), specWith(t, everyBudget), []string{srv.URL + "/"}, check.Options{
		Auditor: f, Headers: http.Header{"X-Token": {"secret"}}, Agent: "walker-test",
	})
	require.NoError(t, err)
	assert.Equal(t, 3, res.ExitCode())

	messages := make([]string, 0, len(res.Pages[0].Findings))
	for _, finding := range res.Pages[0].Findings {
		messages = append(messages, finding.Message)
	}
	assert.Equal(t, []string{
		"LCP 3s, at most 2s (desktop)",
		"LCP 3s in the slowest of 1 runs, at most 2.5s (desktop)",
		"FCP 2s, at most 1s (desktop)",
		"TBT 400ms, at most 100ms (desktop)",
		"CLS 0.2, at most 0.1 (desktop)",
		"performance score 50, at least 90 (desktop)",
		"longest task 300ms, at most 100ms (desktop)",
		"LCP element div (body > div.hero) is not one of img",
		`layout shift 0.2 from #promo-banner matches forbidden "banner"`,
	}, messages)

	v := res.Pages[0].Vitals
	require.NotNil(t, v)
	assert.Equal(t, check.Vitals{
		FormFactor: "desktop", Runs: 1, LighthouseVersion: "12.3.0",
		LCP: 3 * time.Second, FCP: 2 * time.Second, TBT: 400 * time.Millisecond, LongestTask: 300 * time.Millisecond,
		CLS: 0.2, Score: 50,
		LCPElement: check.Element{Tag: "div", Selector: "body > div.hero", Snippet: "<div class=hero>"},
	}, *v)

	require.Len(t, f.calls, 1)
	assert.Equal(t, "desktop", f.calls[0].opts.FormFactor)
	assert.Equal(t, "secret", f.calls[0].opts.Header.Get("X-Token"))
	assert.Equal(t, "walker-test", f.calls[0].opts.Header.Get("User-Agent"))
}

func TestPagesWebVitalsMissingAuditAndError(t *testing.T) {
	srv := okPage(t)
	spec := specWith(t, "  - id: tasks\n    type: web-vitals\n    sample: 1\n    max-task: 100ms\n")

	missing := &fakeAuditor{metrics: check.Metrics{Version: "12.3.0", Missing: []string{"long-tasks"}}}
	res, err := check.Pages(context.Background(), spec, []string{srv.URL + "/"}, check.Options{Auditor: missing})
	require.NoError(t, err)
	require.Len(t, res.Pages[0].Findings, 1)
	assert.Equal(t, "lighthouse output has no long-tasks audit", res.Pages[0].Findings[0].Message)

	failing := &fakeAuditor{err: assert.AnError}
	res, err = check.Pages(context.Background(), spec, []string{srv.URL + "/"}, check.Options{Auditor: failing})
	require.NoError(t, err)
	require.Len(t, res.Pages[0].Findings, 1)
	assert.Contains(t, res.Pages[0].Findings[0].Message, "lighthouse")
}

func TestPagesWebVitalsWithoutAuditorFails(t *testing.T) {
	srv := okPage(t)
	spec := specWith(t, "  - id: tasks\n    type: web-vitals\n    sample: 1\n    max-task: 100ms\n")
	res, err := check.Pages(context.Background(), spec, []string{srv.URL + "/"}, check.Options{})
	require.NoError(t, err)
	assert.Equal(t, 3, res.ExitCode())
	assert.Contains(t, res.Pages[0].Findings[0].Message, "cannot run")
}

func TestCrawlPassesTheAuditorOn(t *testing.T) {
	srv := demoServer(t)
	spec := specWith(t, "  - id: home\n    type: web-vitals\n    sample: 1\n    max-lcp: 2s\n")
	f := &fakeAuditor{metrics: check.Metrics{Version: "12.3.0", LCP: time.Second}}
	res, err := check.Crawl(context.Background(), spec, check.Site{BaseURL: srv.URL}, check.Options{GroupHeader: demoshop.GroupHeader, Auditor: f})
	require.NoError(t, err)
	assert.Len(t, f.calls, 1)
	var measured int
	for _, p := range res.Pages {
		if p.Vitals != nil {
			measured++
		}
	}
	assert.Equal(t, 1, measured)
}

func TestLighthouseNeedsABinary(t *testing.T) {
	_, err := check.Lighthouse(filepath.Join(t.TempDir(), "missing"))
	assert.Error(t, err)
}

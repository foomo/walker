package ci

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type auditCall struct {
	url, factor string
	header      http.Header
}

// fakeAuditor answers from fn, which gets the number of the call for the same
// page and form factor, and records how it was called.
type fakeAuditor struct {
	fn    func(url string, opts sitecheck.AuditOptions, n int) (sitecheck.Metrics, error)
	delay time.Duration

	mu          sync.Mutex
	calls       []auditCall
	perKey      map[string]int
	inFlight    int
	maxInFlight int
}

func (f *fakeAuditor) Audit(_ context.Context, target string, opts sitecheck.AuditOptions) (sitecheck.Metrics, error) {
	f.mu.Lock()
	if f.perKey == nil {
		f.perKey = map[string]int{}
	}
	key := target + "|" + opts.FormFactor
	n := f.perKey[key]
	f.perKey[key]++
	f.calls = append(f.calls, auditCall{target, opts.FormFactor, opts.Header.Clone()})
	f.inFlight++
	f.maxInFlight = max(f.maxInFlight, f.inFlight)
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.inFlight--
		f.mu.Unlock()
	}()
	time.Sleep(f.delay)
	return f.fn(target, opts, n)
}

func lcpOf(d time.Duration) func(string, sitecheck.AuditOptions, int) (sitecheck.Metrics, error) {
	return func(string, sitecheck.AuditOptions, int) (sitecheck.Metrics, error) {
		return sitecheck.Metrics{Version: "12.3.0", LCP: d, Score: 90}, nil
	}
}

func okServer(t *testing.T, paths ...string) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	for _, p := range paths {
		mux.HandleFunc(p, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<html><body>ok</body></html>")
		})
	}
	return mux
}

func TestVitalsPassAndBreak(t *testing.T) {
	srv := serve(t, okServer(t, "/"))
	rules := loadChecks(t, `
rules:
  - id: home-vitals
    type: web-vitals
    sample: 1
    max-lcp: 2.5s
`)
	pass := ValidatePages(t.Context(), nil, []string{srv.URL + "/"}, ValidateOptions{Checks: rules, Auditor: &fakeAuditor{fn: lcpOf(2 * time.Second)}})[0]
	assert.Empty(t, messagesOf(pass, "home-vitals"))
	assert.Contains(t, pass.Ran, "home-vitals")
	require.NotNil(t, pass.Vitals)
	assert.Equal(t, 2*time.Second, pass.Vitals.LCP)
	assert.Equal(t, "mobile", pass.Vitals.FormFactor)
	assert.Equal(t, "12.3.0", pass.Vitals.LighthouseVersion)

	broken := ValidatePages(t.Context(), nil, []string{srv.URL + "/"}, ValidateOptions{Checks: rules, Auditor: &fakeAuditor{fn: lcpOf(3400 * time.Millisecond)}})[0]
	assert.Equal(t, []string{"LCP 3.4s, at most 2.5s (mobile)"}, messagesOf(broken, "home-vitals"))
}

func TestVitalsNoAuditor(t *testing.T) {
	srv := serve(t, okServer(t, "/a", "/b", "/c"))
	rules := loadChecks(t, `
rules:
  - id: one
    type: web-vitals
    sample: 3
    max-lcp: 2s
  - id: two
    type: web-vitals
    sample: 3
    min-score: 90
`)
	urls := []string{srv.URL + "/c", srv.URL + "/a", srv.URL + "/b"}
	results := ValidatePages(t.Context(), nil, urls, ValidateOptions{Checks: rules})
	byURL := map[string]PageResult{}
	for _, r := range results {
		byURL[r.URL] = r
	}
	for _, id := range []string{"one", "two"} {
		var pages []string
		for u, r := range byURL {
			for _, m := range messagesOf(r, id) {
				assert.Contains(t, m, "cannot run")
				assert.Contains(t, m, "--lighthouse")
				pages = append(pages, u)
			}
		}
		assert.Equal(t, []string{srv.URL + "/a"}, pages, "one finding per rule, on its first selected page")
	}
}

func TestVitalsHeaders(t *testing.T) {
	srv := serve(t, okServer(t, "/a", "/b"))
	rules := loadChecks(t, `
rules:
  - id: with
    type: web-vitals
    when: {url: /a$}
    max-lcp: 2s
    send-headers: true
  - id: without
    type: web-vitals
    when: {url: /b$}
    max-lcp: 2s
`)
	f := &fakeAuditor{fn: lcpOf(time.Second)}
	ValidatePages(t.Context(), nil, []string{srv.URL + "/a", srv.URL + "/b"}, ValidateOptions{
		Checks: rules, Auditor: f, Agent: "walker-test", Headers: http.Header{"X-Token": {"secret"}},
	})
	require.Len(t, f.calls, 2)
	for _, c := range f.calls {
		assert.Equal(t, "walker-test", c.header.Get("User-Agent"))
		if strings.HasSuffix(c.url, "/a") {
			assert.Equal(t, "secret", c.header.Get("X-Token"))
		} else {
			assert.Empty(t, c.header.Get("X-Token"), "the header stays at home without send-headers")
		}
	}
}

func TestVitalsDedupe(t *testing.T) {
	srv := serve(t, okServer(t, "/"))
	rules := loadChecks(t, `
rules:
  - id: three
    type: web-vitals
    sample: 1
    max-lcp-worst: 4s
    runs: 3
  - id: five
    type: web-vitals
    sample: 1
    max-lcp-worst: 4s
    runs: 5
  - id: desktop
    type: web-vitals
    sample: 1
    max-lcp: 2s
    form-factor: desktop
`)
	f := &fakeAuditor{fn: func(_ string, opts sitecheck.AuditOptions, n int) (sitecheck.Metrics, error) {
		lcp := time.Second
		if n >= 3 && opts.FormFactor == "mobile" {
			lcp = 9 * time.Second
		}
		return sitecheck.Metrics{Version: "12.3.0", LCP: lcp}, nil
	}}
	res := ValidatePages(t.Context(), nil, []string{srv.URL + "/"}, ValidateOptions{Checks: rules, Auditor: f})[0]
	var mobile, desktop int
	for _, c := range f.calls {
		if c.factor == "mobile" {
			mobile++
		} else {
			desktop++
		}
	}
	assert.Equal(t, 5, mobile, "five audits serve both mobile rules, not eight")
	assert.Equal(t, 1, desktop)
	assert.Empty(t, messagesOf(res, "three"), "the rule with three runs judges its first three")
	assert.Len(t, messagesOf(res, "five"), 1)
	assert.Empty(t, messagesOf(res, "desktop"))
}

func TestVitalsSequential(t *testing.T) {
	paths := make([]string, 0, 8)
	for i := range 8 {
		paths = append(paths, fmt.Sprintf("/p/%d", i))
	}
	srv := serve(t, okServer(t, paths...))
	urls := make([]string, 0, len(paths))
	for _, p := range paths {
		urls = append(urls, srv.URL+p)
	}
	rules := loadChecks(t, `
rules:
  - id: vitals
    type: web-vitals
    sample: 8
    max-lcp: 2s
`)
	f := &fakeAuditor{fn: lcpOf(time.Second), delay: 10 * time.Millisecond}
	ValidatePages(t.Context(), nil, urls, ValidateOptions{Checks: rules, Auditor: f, Concurrency: 4})
	assert.Len(t, f.calls, 8)
	assert.Equal(t, 1, f.maxInFlight)
}

func TestVitalsAuditError(t *testing.T) {
	srv := serve(t, okServer(t, "/"))
	rules := loadChecks(t, `
rules:
  - id: vitals
    type: web-vitals
    sample: 1
    max-lcp: 2s
    runs: 3
`)
	f := &fakeAuditor{fn: func(_ string, _ sitecheck.AuditOptions, n int) (sitecheck.Metrics, error) {
		if n == 1 {
			return sitecheck.Metrics{}, errors.New("NO_FCP: nothing painted")
		}
		return sitecheck.Metrics{Version: "12.3.0", LCP: 9 * time.Second}, nil
	}}
	res := ValidatePages(t.Context(), nil, []string{srv.URL + "/"}, ValidateOptions{Checks: rules, Auditor: f})[0]
	msgs := messagesOf(res, "vitals")
	require.Len(t, msgs, 1, "a failed run fails the page, the slow runs are not judged")
	assert.Contains(t, msgs[0], "lighthouse")
	assert.Contains(t, msgs[0], "NO_FCP: nothing painted")
	assert.Len(t, f.calls, 2, "the audits stop at the first failure")
}

func TestVitalsVersion(t *testing.T) {
	srv := serve(t, okServer(t, "/a", "/b", "/c"))
	rules := loadChecks(t, `
rules:
  - id: vitals
    type: web-vitals
    sample: 3
    max-lcp: 2s
    lighthouse-major: 12
`)
	f := &fakeAuditor{fn: func(string, sitecheck.AuditOptions, int) (sitecheck.Metrics, error) {
		return sitecheck.Metrics{Version: "11.0.0", LCP: time.Second}, nil
	}}
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/a", srv.URL + "/b", srv.URL + "/c"}, ValidateOptions{Checks: rules, Auditor: f})
	var found []string
	for _, r := range results {
		for _, m := range messagesOf(r, "vitals") {
			assert.Contains(t, m, "11.0.0")
			found = append(found, r.URL)
		}
		if r.URL != srv.URL+"/a" {
			assert.NotContains(t, r.Ran, "vitals", "a wrong Lighthouse judges nothing")
		}
	}
	assert.Equal(t, []string{srv.URL + "/a"}, found)
	assert.Len(t, f.calls, 1, "the other pages are not audited with the wrong version")
}

func TestVitalsSelection(t *testing.T) {
	mux := okServer(t, "/p/1", "/about")
	srv := serve(t, mux)
	rules := loadChecks(t, `
rules:
  - id: vitals
    type: web-vitals
    when: {url: /p/}
    max-lcp: 2s
`)
	f := &fakeAuditor{fn: lcpOf(time.Second)}
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/p/1", srv.URL + "/about", srv.URL + "/p/gone"}, ValidateOptions{Checks: rules, Auditor: f})
	audited := make([]string, 0, len(f.calls))
	for _, c := range f.calls {
		audited = append(audited, strings.TrimPrefix(c.url, srv.URL))
	}
	sort.Strings(audited)
	assert.Equal(t, []string{"/p/1"}, audited, "a page that does not match or did not load is not audited")
	assert.True(t, slices.Contains(results[0].Ran, "vitals"))
}

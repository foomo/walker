package ci

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ttfbServer answers the page request of the validation as a normal page and
// every request with Connection: close, which only the ttfb pass sends, with
// the given behaviour.
type ttfbServer struct {
	mu       sync.Mutex
	measured map[string]int
	inFlight atomic.Int32
	maxSeen  atomic.Int32
}

func (s *ttfbServer) handler(delay time.Duration, status int, onMeasured func()) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if !r.Close {
			_, _ = w.Write([]byte("<html><body>ok</body></html>"))
			return
		}
		s.mu.Lock()
		if s.measured == nil {
			s.measured = map[string]int{}
		}
		s.measured[r.URL.Path]++
		s.mu.Unlock()
		now := s.inFlight.Add(1)
		defer s.inFlight.Add(-1)
		for {
			seen := s.maxSeen.Load()
			if now <= seen || s.maxSeen.CompareAndSwap(seen, now) {
				break
			}
		}
		if onMeasured != nil {
			onMeasured()
		}
		time.Sleep(delay)
		w.WriteHeader(status)
		_, _ = w.Write([]byte("<html><body>ok</body></html>"))
	})
}

func TestTTFBPass(t *testing.T) {
	s := &ttfbServer{}
	srv := serve(t, s.handler(60*time.Millisecond, http.StatusOK, nil))
	rules := loadChecks(t, `
rules:
  - id: server-response
    type: ttfb
    sample: 1
    max-ttfb: 5s
    requests: 5
    warmup: 1
`)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/p/1"}, ValidateOptions{Checks: rules, Concurrency: 4})
	require.Len(t, results, 1)
	res := results[0]
	assert.Empty(t, messagesOf(res, "server-response"))
	assert.Contains(t, res.Ran, "server-response")
	assert.Equal(t, 6, s.measured["/p/1"], "one warm-up and five counted requests")
	assert.Equal(t, int32(1), s.maxSeen.Load(), "the requests do not overlap")
	require.NotNil(t, res.Vitals)
	assert.Equal(t, 5, res.Vitals.TTFBRequests)
	assert.Equal(t, 75, res.Vitals.TTFBPercentile)
	assert.GreaterOrEqual(t, res.Vitals.TTFB, 60*time.Millisecond)
}

func TestTTFBBreak(t *testing.T) {
	s := &ttfbServer{}
	srv := serve(t, s.handler(60*time.Millisecond, http.StatusOK, nil))
	rules := loadChecks(t, `
rules:
  - id: server-response
    type: ttfb
    sample: 1
    max-ttfb: 20ms
    requests: 5
    warmup: 0
`)
	res := ValidatePages(t.Context(), nil, []string{srv.URL + "/p/1"}, ValidateOptions{Checks: rules})[0]
	msgs := messagesOf(res, "server-response")
	require.Len(t, msgs, 1)
	assert.True(t, strings.HasPrefix(msgs[0], "TTFB p75 "), msgs[0])
	assert.Contains(t, msgs[0], "over 5 requests, at most 20ms")
}

func TestTTFBFailingPage(t *testing.T) {
	s := &ttfbServer{}
	srv := serve(t, s.handler(0, http.StatusServiceUnavailable, nil))
	rules := loadChecks(t, `
rules:
  - id: server-response
    type: ttfb
    sample: 1
    max-ttfb: 5s
    requests: 5
    warmup: 1
`)
	res := ValidatePages(t.Context(), nil, []string{srv.URL + "/p/1"}, ValidateOptions{Checks: rules})[0]
	msgs := messagesOf(res, "server-response")
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0], "503")
	assert.Equal(t, 1, s.measured["/p/1"], "the first failing request ends the measurement")
	if res.Vitals != nil {
		assert.Zero(t, res.Vitals.TTFB)
	}
}

func TestTTFBSelection(t *testing.T) {
	s := &ttfbServer{}
	srv := serve(t, s.handler(0, http.StatusOK, nil))
	rules := loadChecks(t, `
rules:
  - id: server-response
    type: ttfb
    when: {url: /p/}
    max-ttfb: 5s
    requests: 5
    warmup: 0
`)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/p/1", srv.URL + "/about"}, ValidateOptions{Checks: rules})
	assert.Equal(t, 5, s.measured["/p/1"])
	assert.Zero(t, s.measured["/about"])
	assert.NotContains(t, results[1].Ran, "server-response")

	missing := &ttfbServer{}
	gone := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Close {
			missing.mu.Lock()
			missing.measured = map[string]int{"hit": 1}
			missing.mu.Unlock()
		}
		http.NotFound(w, r)
	}))
	ValidatePages(t.Context(), nil, []string{gone.URL + "/p/1"}, ValidateOptions{Checks: rules})
	assert.Empty(t, missing.measured, "a page that did not load is not measured")
}

func TestTTFBCancel(t *testing.T) {
	s := &ttfbServer{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv := serve(t, s.handler(10*time.Millisecond, http.StatusOK, cancel))
	rules := loadChecks(t, `
rules:
  - id: server-response
    type: ttfb
    sample: 1
    max-ttfb: 5s
    requests: 20
    warmup: 1
`)
	start := time.Now()
	ValidatePages(ctx, nil, []string{srv.URL + "/p/1"}, ValidateOptions{Checks: rules})
	assert.Less(t, time.Since(start), time.Second)
	assert.LessOrEqual(t, s.measured["/p/1"], 2, "the loop stops once the context is done")
}

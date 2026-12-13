package crawler

import (
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWalkerAnswersConcurrentCallers(t *testing.T) {
	testServer := httptest.NewServer(demoHandler(t))
	defer testServer.Close()
	w := New(nil)
	defer w.Stop()
	_, err := w.Walk(t.Context(), scheduleTestConf(testServer.URL, time.Hour), Options{})
	require.NoError(t, err)

	var wg sync.WaitGroup
	var unanswered atomic.Int64
	for range 8 {
		wg.Go(func() {
			for range 200 {
				if w.Status().Started.IsZero() {
					unanswered.Add(1)
				}
				if complete, running := w.Statuses(); complete == nil && running == nil {
					unanswered.Add(1)
				}
			}
		})
	}
	wg.Wait()
	assert.Zero(t, unanswered.Load(), "callers got the request of another caller instead of the status")
}

func TestWalkerReturnsAfterStop(t *testing.T) {
	w := New(nil)
	w.Stop()

	returned := make(chan struct{})
	go func() {
		defer close(returned)
		w.Status()
		w.Statuses()
		w.Restart()
		w.Stop()
		_, err := w.Walk(t.Context(), scheduleTestConf("http://127.0.0.1:1", time.Hour), Options{})
		assert.ErrorIs(t, err, ErrStopped)
	}()
	select {
	case <-returned:
	case <-time.After(2 * time.Second):
		t.Fatal("a call on a stopped walker blocks")
	}
}

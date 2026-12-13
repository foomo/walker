package sitecheck

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRobotsCache(t *testing.T) {
	var calls atomic.Int32
	var urls sync.Map
	robots, err := ParseRobots(200, []byte("User-agent: *\nDisallow: /x\n"))
	require.NoError(t, err)
	cache := NewRobotsCache(func(_ context.Context, u string) (*Robots, error) {
		calls.Add(1)
		urls.Store(u, true)
		if u == "https://down.example.com/robots.txt" {
			return nil, errors.New("boom")
		}
		return robots, nil
	}, 0)

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			got, err := cache.For(t.Context(), mustURL(t, "https://www.example.com/a?b=1"))
			require.NoError(t, err)
			assert.False(t, got.Allows("*", mustURL(t, "https://www.example.com/x")))
		})
	}
	wg.Wait()
	_, err = cache.For(t.Context(), mustURL(t, "https://www.example.com/other"))
	require.NoError(t, err)
	assert.EqualValues(t, 1, calls.Load(), "once per host")

	_, err = cache.For(t.Context(), mustURL(t, "http://www.example.com/a"))
	require.NoError(t, err)
	assert.EqualValues(t, 2, calls.Load(), "the scheme is another origin")
	_, ok := urls.Load("http://www.example.com/robots.txt")
	assert.True(t, ok)

	_, err = cache.For(t.Context(), mustURL(t, "https://down.example.com/"))
	require.ErrorContains(t, err, "boom")
	_, err = cache.For(t.Context(), mustURL(t, "https://down.example.com/"))
	require.ErrorContains(t, err, "boom")
	assert.EqualValues(t, 3, calls.Load(), "a failure is remembered as well")
}

func TestRobotsCacheExpires(t *testing.T) {
	var calls atomic.Int32
	cache := NewRobotsCache(func(context.Context, string) (*Robots, error) {
		calls.Add(1)
		return ParseRobots(404, nil)
	}, 20*time.Millisecond)
	_, err := cache.For(t.Context(), mustURL(t, "https://www.example.com/"))
	require.NoError(t, err)
	_, err = cache.For(t.Context(), mustURL(t, "https://www.example.com/"))
	require.NoError(t, err)
	assert.EqualValues(t, 1, calls.Load())
	time.Sleep(40 * time.Millisecond)
	_, err = cache.For(t.Context(), mustURL(t, "https://www.example.com/"))
	require.NoError(t, err)
	assert.EqualValues(t, 2, calls.Load())
}

package crawler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWalkEndsWithItsContext(t *testing.T) {
	testServer := httptest.NewServer(demoHandler(t))
	defer testServer.Close()
	ctx, cancel := context.WithCancel(t.Context())
	w := New(nil)
	defer w.Stop()
	_, err := w.Walk(ctx, scheduleTestConf(testServer.URL, time.Hour), Options{})
	require.NoError(t, err)

	cancel()
	select {
	case <-w.chanDone:
	case <-time.After(2 * time.Second):
		t.Fatal("the scrape loop runs on after the context of its walk is done")
	}
	assert.True(t, w.Status().Started.IsZero(), "a stopped walker has no status")
}

func TestScrapeReturnsTheErrorOfTheValidationFunc(t *testing.T) {
	baseURL, err := url.Parse("https://shop.test/")
	require.NoError(t, err)
	pool := newClientPool(1, "test", false, false)
	pool.clients[0].client.Transport = pageShop(http.StatusOK, nil, "<html><head><title>shop</title></head><body></body></html>")
	s := scraper{
		baseURL: baseURL,
		validationFunc: func(vo.Structure, any) (vo.Validations, error) {
			return nil, errors.New("not valid")
		},
	}

	r := s.scrape(t.Context(), pool.clients[0], baseURL.String())

	assert.Equal(t, "not valid", r.result.Error)
	assert.Equal(t, "shop", r.result.Structure.Title, "what was found before the error is kept")
	assert.Same(t, pool.clients[0], r.client, "the client comes back, so the loop can free it")
}

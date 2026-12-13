package check_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/foomo/walker/go/check"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type staticRenderer string

func (r staticRenderer) Render(context.Context, string, http.Header) ([]byte, error) {
	return []byte(r), nil
}

func TestPagesRenderedRules(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body><h1>Shoes</h1></body></html>`))
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "checks.yaml"), []byte("rules:\n  - id: hydration\n    type: rendered\n    sources: [{select: h1, text: true}]\n"), 0o644))
	spec, err := check.Load(dir)
	require.NoError(t, err)

	res, err := check.Pages(context.Background(), spec, []string{srv.URL + "/"}, check.Options{})
	require.NoError(t, err)
	assert.Equal(t, 3, res.ExitCode(), "without a browser the rule fails")

	res, err = check.Pages(context.Background(), spec, []string{srv.URL + "/"}, check.Options{Renderer: staticRenderer(`<html><body><h1>Shoes</h1></body></html>`)})
	require.NoError(t, err)
	assert.Equal(t, 0, res.ExitCode())

	res, err = check.Pages(context.Background(), spec, []string{srv.URL + "/"}, check.Options{Renderer: staticRenderer(`<html><body><h1>Boots</h1></body></html>`)})
	require.NoError(t, err)
	assert.Equal(t, 3, res.ExitCode())
}

func TestChromeViewport(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "chrome")
	require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\nprintf '<html><body><h1>'; for a in \"$@\"; do printf '[%s]' \"$a\"; done; printf '</h1></body></html>'\n"), 0o755))

	r, err := check.ChromeViewport(bin, 390, 844)
	require.NoError(t, err)
	html, err := r.Render(context.Background(), "https://x/", nil)
	require.NoError(t, err)
	assert.Contains(t, string(html), "[--window-size=390,844]")

	for _, size := range [][2]int{{0, 844}, {390, 0}, {-1, -1}} {
		_, err := check.ChromeViewport(bin, size[0], size[1])
		assert.Error(t, err, size)
	}
}

func TestRendererIsNilWhenTheBrowserIsMissing(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")

	chrome, err := check.Chrome(missing)
	require.Error(t, err)
	assert.Equal(t, chrome, nil, "Chrome returned a non-nil Renderer with an error: %#v", chrome)

	lightpanda, err := check.Lightpanda(missing)
	require.Error(t, err)
	assert.Equal(t, lightpanda, nil, "Lightpanda returned a non-nil Renderer with an error: %#v", lightpanda)
}

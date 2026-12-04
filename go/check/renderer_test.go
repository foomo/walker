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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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

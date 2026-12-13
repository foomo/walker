package render

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fakeChrome(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "chrome")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755))
	return path
}

func TestChrome_Render(t *testing.T) {
	c := &Chrome{Path: fakeChrome(t, `printf '<html>'; for a in "$@"; do printf '[%s]' "$a"; done; printf '</html>'`), Insecure: true, Args: []string{"--no-sandbox"}}
	got, err := c.Render(context.Background(), "https://x/p", http.Header{"User-Agent": {"Bot/1"}})
	require.NoError(t, err)
	html := string(got)
	for _, want := range []string{"[--headless=new]", "[--dump-dom]", "[--user-agent=Bot/1]", "[--ignore-certificate-errors]", "[--no-sandbox]", "[--virtual-time-budget=10000]", "[https://x/p]"} {
		assert.Contains(t, html, want)
	}
	assert.True(t, strings.HasSuffix(html, "[https://x/p]</html>"), "the url comes last")
}

func TestChrome_Failures(t *testing.T) {
	_, err := (&Chrome{Path: fakeChrome(t, "echo boom >&2; exit 3")}).Render(context.Background(), "https://x/", nil)
	require.ErrorContains(t, err, "boom")

	_, err = (&Chrome{Path: fakeChrome(t, "exit 0")}).Render(context.Background(), "https://x/", nil)
	require.ErrorContains(t, err, "no html")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = (&Chrome{Path: fakeChrome(t, "sleep 5")}).Render(ctx, "https://x/", nil)
	assert.ErrorIs(t, err, context.Canceled)
}

func TestFind(t *testing.T) {
	path := fakeChrome(t, "exit 0")
	got, err := Find(path)
	require.NoError(t, err)
	assert.Equal(t, path, got)
	t.Setenv("CHROME_BIN", path)
	got, err = Find("auto")
	require.NoError(t, err)
	assert.Equal(t, path, got)
	_, err = Find("/nonexistent/chrome")
	assert.Error(t, err)
}

// TestChrome_Real needs a browser: WALKER_TEST_CHROME=1 go test ./internal/render
func TestChrome_Real(t *testing.T) {
	if os.Getenv("WALKER_TEST_CHROME") == "" {
		t.Skip("set WALKER_TEST_CHROME=1 to run a real Chrome")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body><h1>raw</h1><script>document.querySelector("h1").textContent = "hydrated " + navigator.userAgent</script></body></html>`))
	}))
	defer srv.Close()
	c, err := New("auto")
	require.NoError(t, err)
	got, err := c.Render(context.Background(), srv.URL, http.Header{"User-Agent": {"WalkerTest/1"}})
	require.NoError(t, err)
	assert.Contains(t, string(got), "hydrated WalkerTest/1")
}

func TestChrome_Viewport(t *testing.T) {
	script := `printf '<html>'; for a in "$@"; do printf '[%s]' "$a"; done; printf '</html>'`
	got, err := (&Chrome{Path: fakeChrome(t, script), Viewport: Viewport{Width: 390, Height: 844}}).Render(context.Background(), "https://x/p", nil)
	require.NoError(t, err)
	assert.Contains(t, string(got), "[--window-size=390,844]")
	assert.True(t, strings.HasSuffix(string(got), "[https://x/p]</html>"), "the url still comes last")

	got, err = (&Chrome{Path: fakeChrome(t, script)}).Render(context.Background(), "https://x/p", nil)
	require.NoError(t, err)
	assert.NotContains(t, string(got), "--window-size")
}

func TestChrome_DoesNotWaitForHelperProcesses(t *testing.T) {
	t.Run("a browser that is stopped", func(t *testing.T) {
		t.Parallel()
		c := &Chrome{Path: fakeChrome(t, "sleep 15 &\nwait"), Timeout: 200 * time.Millisecond}
		start := time.Now()
		_, err := c.Render(context.Background(), "https://x/", nil)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Less(t, time.Since(start), 10*time.Second, "a helper that keeps the pipes open is not waited for")
	})
	t.Run("a browser that is done", func(t *testing.T) {
		t.Parallel()
		c := &Chrome{Path: fakeChrome(t, "sleep 15 &\nprintf '<html>done</html>'")}
		start := time.Now()
		got, err := c.Render(context.Background(), "https://x/", nil)
		require.NoError(t, err)
		assert.Equal(t, "<html>done</html>", string(got))
		assert.Less(t, time.Since(start), 10*time.Second)
	})
}

func TestCaptureKeepsTheFirstBytes(t *testing.T) {
	c := &capture{limit: 5}
	for _, part := range []string{"abc", "defg", "hi"} {
		n, err := c.Write([]byte(part))
		require.NoError(t, err)
		assert.Equal(t, len(part), n, "the process must not see a short write")
	}
	assert.Equal(t, "abcde", c.buf.String())
	assert.True(t, c.truncated)

	whole := &capture{limit: 5}
	_, _ = whole.Write([]byte("abcde"))
	assert.False(t, whole.truncated)
}

package render

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLightpanda_Render(t *testing.T) {
	l := &Lightpanda{Path: fakeChrome(t, `printf '<html>'; for a in "$@"; do printf '[%s]' "$a"; done; printf '</html>'`), Wait: 2500 * time.Millisecond, Insecure: true}
	got, err := l.Render(context.Background(), "https://x/p", http.Header{"User-Agent": {"Bot/1"}, "Cookie": {"a=b"}, "X-Env": {"stage"}})
	require.NoError(t, err)
	assert.Equal(t, "<html>[fetch][--dump][html][--wait-ms][2500][--insecure-disable-tls-host-verification][--user-agent][Bot/1][--http-header][Cookie: a=b][--http-header][X-Env: stage][https://x/p]</html>", string(got))
}

func TestLightpanda_DisablesTelemetry(t *testing.T) {
	l := &Lightpanda{Path: fakeChrome(t, `printf '<html>%s</html>' "$LIGHTPANDA_DISABLE_TELEMETRY"`)}
	t.Setenv("LIGHTPANDA_DISABLE_TELEMETRY", "")
	os.Unsetenv("LIGHTPANDA_DISABLE_TELEMETRY")
	got, err := l.Render(context.Background(), "https://x/", nil)
	require.NoError(t, err)
	assert.Equal(t, "<html>true</html>", string(got))

	t.Setenv("LIGHTPANDA_DISABLE_TELEMETRY", "1")
	got, err = l.Render(context.Background(), "https://x/", nil)
	require.NoError(t, err)
	assert.Equal(t, "<html>1</html>", string(got), "an environment that has it is left alone")
}

func TestLightpanda_Failures(t *testing.T) {
	ok := &Lightpanda{Path: fakeChrome(t, "echo '<html></html>'")}
	_, err := ok.Render(context.Background(), "https://x/", http.Header{"User-Agent": {"Mozilla/5.0 (compatible; Googlebot/2.1)"}})
	assert.ErrorContains(t, err, "Mozilla")

	_, err = (&Lightpanda{Path: fakeChrome(t, "echo boom >&2; exit 2")}).Render(context.Background(), "https://x/", nil)
	assert.ErrorContains(t, err, "boom")

	_, err = (&Lightpanda{Path: fakeChrome(t, "exit 0")}).Render(context.Background(), "https://x/", nil)
	assert.ErrorContains(t, err, "no html")
}

func TestFindLightpanda(t *testing.T) {
	path := fakeChrome(t, "exit 0")
	got, err := FindLightpanda(path)
	require.NoError(t, err)
	assert.Equal(t, path, got)
	t.Setenv("LIGHTPANDA_BIN", path)
	got, err = FindLightpanda("auto")
	require.NoError(t, err)
	assert.Equal(t, path, got)
	t.Setenv("LIGHTPANDA_BIN", "")
	t.Setenv("PATH", "/nonexistent")
	_, err = FindLightpanda("")
	assert.Error(t, err)
}

// TestLightpanda_Real needs the binary: WALKER_TEST_LIGHTPANDA=1 go test ./internal/render
func TestLightpanda_Real(t *testing.T) {
	if os.Getenv("WALKER_TEST_LIGHTPANDA") == "" {
		t.Skip("set WALKER_TEST_LIGHTPANDA=1 to run a real Lightpanda")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body><h1>raw</h1><script>document.querySelector("h1").textContent = "hydrated"</script></body></html>`))
	}))
	defer srv.Close()
	l, err := NewLightpanda("auto")
	require.NoError(t, err)
	got, err := l.Render(context.Background(), srv.URL, http.Header{"User-Agent": {"WalkerTest/1"}})
	require.NoError(t, err)
	assert.True(t, strings.Contains(string(got), "hydrated"), string(got))
}

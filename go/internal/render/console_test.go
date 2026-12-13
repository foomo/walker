package render

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseConsole(t *testing.T) {
	stderr := `[1206/115058.654903:ERROR:third_party/crashpad/crashpad/util/mach/bootstrap.cc:65] noise
[85076:12516918:1206/115148.725570:INFO:CONSOLE:0] "The resource https://x/hero.jpg was preloaded using link preload but not used within a few seconds from the window's load event.", source: https://x/ (0)
[85076:12516918:1206/115148.725571:INFO:CONSOLE(12)] "multi
line", source: https://x/app.js (12)
[85076:12516918:1206/115148.725572:WARNING:CONSOLE:3] "with, comma", source: https://x/a b.js (3)
[85076:12516918:1206/115148.725573:ERROR:chrome/browser/x.cc:1] not a console line
`
	assert.Equal(t, []sitecheck.ConsoleMessage{
		{Text: "The resource https://x/hero.jpg was preloaded using link preload but not used within a few seconds from the window's load event.", Source: "https://x/", Line: 0},
		{Text: "multi\nline", Source: "https://x/app.js", Line: 12},
		{Text: "with, comma", Source: "https://x/a b.js", Line: 3},
	}, parseConsole(stderr))
	assert.Empty(t, parseConsole(""))
}

func TestChrome_Console(t *testing.T) {
	script := `printf '<html></html>'
for a in "$@"; do echo "$a" >> "$0.args"; done
echo '[1:2:1206/115148.725570:INFO:CONSOLE:0] "unused preload", source: https://x/ (0)' >&2`
	path := fakeChrome(t, script)
	c := &Chrome{Path: path}
	got, err := c.Console(context.Background(), "https://x/", http.Header{})
	require.NoError(t, err)
	assert.Equal(t, []sitecheck.ConsoleMessage{{Text: "unused preload", Source: "https://x/", Line: 0}}, got)

	html, err := c.Render(context.Background(), "https://x/", http.Header{})
	require.NoError(t, err)
	assert.Equal(t, "<html></html>", string(html))
}

func TestChrome_ConsoleLogsOnlyWhenAsked(t *testing.T) {
	path := fakeChrome(t, `for a in "$@"; do printf '[%s]' "$a"; done`)
	c := &Chrome{Path: path}
	html, err := c.Render(context.Background(), "https://x/", nil)
	require.NoError(t, err)
	assert.NotContains(t, string(html), "enable-logging")
}

// TestChrome_RealConsole needs a browser: WALKER_TEST_CHROME=1 go test ./internal/render
// It is the check that Chrome writes the unused-preload warning to stderr in the
// format parseConsole reads.
func TestChrome_RealConsole(t *testing.T) {
	if os.Getenv("WALKER_TEST_CHROME") == "" {
		t.Skip("set WALKER_TEST_CHROME=1 to run a real Chrome")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/unused.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("x"))
		default:
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head><link rel="preload" as="image" href="/unused.png"></head><body><script>console.warn("from the page")</script></body></html>`))
		}
	}))
	defer srv.Close()
	c, err := New("auto")
	require.NoError(t, err)
	got, err := c.Console(context.Background(), srv.URL, nil)
	require.NoError(t, err)
	texts := make([]string, 0, len(got))
	for _, m := range got {
		texts = append(texts, m.Text)
	}
	assert.Contains(t, texts, "from the page")
	assert.True(t, slices.ContainsFunc(texts, func(s string) bool { return strings.Contains(s, "preloaded using link preload but not used") }), "%q", texts)
}

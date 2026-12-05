package lighthouse

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRealLighthouse(t *testing.T) {
	if os.Getenv("WALKER_TEST_LIGHTHOUSE") != "1" {
		t.Skip("set WALKER_TEST_LIGHTHOUSE=1 to run the real Lighthouse")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html><html lang="en"><head><title>Page</title><meta name="viewport" content="width=device-width"></head><body><main><h1>A heading that is the largest paint</h1><p>Some text.</p></main></body></html>`))
	}))
	t.Cleanup(srv.Close)

	l, err := New("auto")
	require.NoError(t, err)
	if extra := os.Getenv("WALKER_TEST_LIGHTHOUSE_CHROME_FLAGS"); extra != "" {
		l.ChromeFlags = []string{extra}
	}
	m, err := l.Audit(context.Background(), srv.URL+"/", sitecheck.AuditOptions{})
	require.NoError(t, err)
	assert.NotEmpty(t, m.Version)
	assert.Positive(t, m.LCP)
	assert.Greater(t, m.Score, float64(0))
	assert.LessOrEqual(t, m.Score, float64(100))
	assert.Empty(t, m.Missing, "an audit id of the runner is not in this Lighthouse version, see the audit ids in the plan")
	require.NotNil(t, m.LCPElement)
	assert.Equal(t, "h1", m.LCPElement.Tag)

	desktop, err := l.Audit(context.Background(), srv.URL+"/", sitecheck.AuditOptions{FormFactor: "desktop"})
	require.NoError(t, err, "the desktop preset must be accepted")
	assert.Positive(t, desktop.LCP)
}

package crawler

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/foomo/walker/go/internal/config"
	"github.com/foomo/walker/go/internal/demoshop"
	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWalkLoadedUsesTheGivenShapesAndRules(t *testing.T) {
	server := httptest.NewServer(demoHandler(t))
	defer server.Close()
	root, err := semanticshape.LoadRoot(demoshop.ShapesDir())
	require.NoError(t, err)
	rules, err := sitecheck.Load([]byte("rules:\n  - id: needs-header\n    type: header\n    name: X-Missing\n    count: 1\n"))
	require.NoError(t, err)

	w := New(nil)
	conf := &config.Config{
		Target:       config.Target{BaseURL: server.URL, Paths: []string{"/"}},
		GroupHeader:  demoshop.GroupHeader,
		IgnoreRobots: true,
		Concurrency:  1,
		Interval:     time.Hour,
	}
	chanStatus, err := w.WalkLoaded(t.Context(), conf, root, rules, Options{})
	require.NoError(t, err)
	var status vo.Status
	select {
	case status = <-chanStatus:
	case <-time.After(20 * time.Second):
		t.Fatal("the cycle did not complete")
	}
	w.Stop()

	result, ok := status.Results[server.URL+"/"]
	require.True(t, ok, "results: %v", status.Results)
	assert.NotNil(t, result.ValidationReport, "the loaded shape root validated the page")
	require.Len(t, result.Checks, 1)
	assert.Equal(t, "needs-header", result.Checks[0].Rule)
}

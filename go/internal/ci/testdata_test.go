package ci

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/foomo/walker/go/internal/demoshop"
	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/stretchr/testify/require"
)

func demoHandler(t *testing.T) http.Handler {
	t.Helper()
	handler, err := demoshop.NewHandler(demoshop.EmbeddedFiles(), false)
	require.NoError(t, err)
	return handler
}

func serve(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

func demoServer(t *testing.T) *httptest.Server {
	t.Helper()
	return serve(t, demoHandler(t))
}

func loadRoot(t *testing.T, dir string) *semanticshape.Root {
	t.Helper()
	root, err := semanticshape.LoadRoot(dir)
	require.NoError(t, err)
	return root
}

func writeShape(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

const longTitleShape = `<html>
    <head>
        <title val:score="10" val:min-length="200" />
    </head>
</html>
`

// failingShapeRoot has only a default shape that no demo page satisfies: the
// title must be 200 characters long
func failingShapeRoot(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeShape(t, dir, "default.semanticshape.html", longTitleShape)
	return dir
}

// groupOnlyShapeRoot has a shape for the group "other" and no default
func groupOnlyShapeRoot(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeShape(t, dir, "groups/other.semanticshape.html", longTitleShape)
	return dir
}

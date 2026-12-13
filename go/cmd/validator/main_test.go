package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/foomo/walker/go/internal/demoshop"
	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const longTitleShape = `<html>
    <head>
        <title val:score="10" val:min-length="200" />
    </head>
</html>
`

func demoServer(t *testing.T) *httptest.Server {
	t.Helper()
	handler, err := demoshop.NewHandler(demoshop.EmbeddedFiles(), false)
	require.NoError(t, err)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

func shapeDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	return dir
}

func failingShapeRoot(t *testing.T) string {
	t.Helper()
	return shapeDir(t, map[string]string{"default.semanticshape.html": longTitleShape})
}

// failingGroupsShapeRoot has a failing shape for every group of the demo shop,
// a crawl needs one per group because a group without a shape is an error
func failingGroupsShapeRoot(t *testing.T) string {
	t.Helper()
	return shapeDir(t, map[string]string{
		"default.semanticshape.html":         longTitleShape,
		"groups/index.semanticshape.html":    longTitleShape,
		"groups/category.semanticshape.html": longTitleShape,
		"groups/product.semanticshape.html":  longTitleShape,
	})
}

// lockedBuffer is stderr of a run: run makes it the default log output, where
// the servers of a test still write after run has returned
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func runCLI(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out bytes.Buffer
	var errOut lockedBuffer
	code = run(t.Context(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestValidateExitCodes(t *testing.T) {
	srv := demoServer(t)
	shapes := demoshop.ShapesDir()
	failing := failingShapeRoot(t)
	lintBroken := shapeDir(t, map[string]string{"plain.html": "<html></html>"})
	page := srv.URL + "/"
	groupHeader := "--group-header=" + demoshop.GroupHeader

	tests := []struct {
		name string
		args []string
		want int
	}{
		{"clean page", []string{"validate", "--shape-root", shapes, groupHeader, page}, 0},
		{"error findings", []string{"validate", "--shape-root", failing, page}, 3},
		{"fail-on none", []string{"validate", "--shape-root", failing, "--fail-on", "none", page}, 0},
		{"min-score", []string{"validate", "--shape-root", failing, "--fail-on", "none", "--min-score", "50", page}, 3},
		{"404", []string{"validate", "--shape-root", shapes, srv.URL + "/nope"}, 2},
		{"lint errors", []string{"validate", "--shape-root", lintBroken, page}, 1},
		{"missing shape root", []string{"validate", page}, 1},
		{"no targets", []string{"validate", "--shape-root", shapes}, 1},
		{"unreadable list", []string{"validate", "--shape-root", shapes, "--list", filepath.Join(t.TempDir(), "none.txt")}, 1},
		{"unknown format", []string{"validate", "--shape-root", shapes, "--format", "xml", page}, 1},
		{"unknown fail-on", []string{"validate", "--shape-root", shapes, "--fail-on", "bogus", page}, 1},
		{"min-score out of range", []string{"validate", "--shape-root", shapes, "--min-score", "101", page}, 1},
		{"bad header", []string{"validate", "--shape-root", shapes, "--header", "nocolon", page}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _, stderr := runCLI(t, tt.args...)
			assert.Equal(t, tt.want, code, stderr)
		})
	}
}

func TestValidateLintErrorsGoToStderr(t *testing.T) {
	lintBroken := shapeDir(t, map[string]string{"plain.html": "<html></html>"})
	code, stdout, stderr := runCLI(t, "validate", "--shape-root", lintBroken, "https://x/")
	assert.Equal(t, 1, code)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "plain.html")
}

func TestValidateList(t *testing.T) {
	srv := demoServer(t)
	list := filepath.Join(t.TempDir(), "pages.txt")
	require.NoError(t, os.WriteFile(list, []byte("# the pages\n\n"+srv.URL+"/\n  "+srv.URL+"/static/style.css  \n"), 0o644))
	code, stdout, stderr := runCLI(t, "validate", "--shape-root", demoshop.ShapesDir(), "--format", "json", "--list", list)
	assert.Equal(t, 2, code, stderr)
	var got struct {
		Summary struct{ Pages, Validated, Errors int }
	}
	require.NoError(t, json.Unmarshal([]byte(stdout), &got))
	assert.Equal(t, 2, got.Summary.Pages)
	assert.Equal(t, 1, got.Summary.Validated)
	assert.Equal(t, 1, got.Summary.Errors)
}

func TestValidateInterspersedFlags(t *testing.T) {
	srv := demoServer(t)
	_, stdout, stderr := runCLI(t, "validate", srv.URL+"/", "--shape-root", demoshop.ShapesDir(), "--format", "json")
	assert.True(t, json.Valid([]byte(stdout)), "stdout %q stderr %q", stdout, stderr)
}

func TestValidateOutputFile(t *testing.T) {
	srv := demoServer(t)
	out := filepath.Join(t.TempDir(), "r.xml")
	code, stdout, stderr := runCLI(t, "validate", "--shape-root", demoshop.ShapesDir(), "--format", "junit", "--output", out, srv.URL+"/")
	assert.Equal(t, 0, code, stderr)
	assert.Empty(t, stdout)
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	assert.Contains(t, string(data), "<testsuite ")
}

func TestLegacyForm(t *testing.T) {
	srv := demoServer(t)
	shapes := demoshop.ShapesDir()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/", nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	require.NoError(t, err)
	root, err := semanticshape.LoadRoot(shapes)
	require.NoError(t, err)
	report, err := root.Validate("index", body)
	require.NoError(t, err)
	var want bytes.Buffer
	report.Print(&want)
	wantCode := 0
	if report.Count(semanticshape.SeverityError) > 0 {
		wantCode = 3
	}

	code, stdout, stderr := runCLI(t, shapes, "index", srv.URL+"/")
	assert.Equal(t, want.String(), stdout)
	assert.Equal(t, wantCode, code, stderr)

	code, _, _ = runCLI(t, failingShapeRoot(t), "default", srv.URL+"/")
	assert.Equal(t, 3, code)

	code, stdout, _ = runCLI(t, shapes, "index", srv.URL+"/nope")
	assert.Equal(t, 2, code)
	assert.Empty(t, stdout)
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"-help"}, {"validate", "-help"}} {
		code, _, stderr := runCLI(t, args...)
		assert.Equal(t, 1, code, args)
		assert.Contains(t, stderr, "validate", args)
	}
	_, _, stderr := runCLI(t)
	assert.Contains(t, stderr, "crawl")
	assert.Contains(t, stderr, "<shape-root> <group>")
}

func writeConfig(t *testing.T, yaml string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(yaml), 0o644))
	return path
}

func demoConfig(t *testing.T, baseURL string) string {
	t.Helper()
	return writeConfig(t, "target: "+baseURL+"/\n"+
		"groupheader: "+demoshop.GroupHeader+"\n"+
		"ignorerobots: true\n"+
		"concurrency: 1\n"+
		"shaperoot: "+demoshop.ShapesDir()+"\n")
}

func slowDemoServer(t *testing.T, delay time.Duration) *httptest.Server {
	t.Helper()
	handler, err := demoshop.NewHandler(demoshop.EmbeddedFiles(), false)
	require.NoError(t, err)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(delay)
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCrawlExitCodes(t *testing.T) {
	srv := demoServer(t)
	slow := slowDemoServer(t, 100*time.Millisecond)
	cfg := demoConfig(t, srv.URL)
	noShapes := writeConfig(t, "target: "+srv.URL+"/\nignorerobots: true\n")
	lintBroken := shapeDir(t, map[string]string{"plain.html": "<html></html>"})

	tests := []struct {
		name   string
		args   []string
		want   int
		stdout string
	}{
		{"fail-on none", []string{"crawl", "--fail-on", "none", cfg}, 0, "Pages:     "},
		{"demo shop pages break their shapes", []string{"crawl", cfg}, 3, "failed:"},
		{"error findings", []string{"crawl", "--shape-root", failingGroupsShapeRoot(t), cfg}, 3, "failed:"},
		{"group without a shape", []string{"crawl", "--shape-root", failingShapeRoot(t), cfg}, 2, "the default shape would apply"},
		{"truncated", []string{"crawl", "--max-pages", "1", demoConfig(t, slow.URL)}, 2, "crawl truncated"},
		{"unreachable", []string{"crawl", "--base-url", "http://127.0.0.1:1", cfg}, 2, ""},
		{"lint errors", []string{"crawl", "--shape-root", lintBroken, cfg}, 1, ""},
		{"no shape root", []string{"crawl", noShapes}, 1, ""},
		{"missing config", []string{"crawl", filepath.Join(t.TempDir(), "none.yaml")}, 1, ""},
		{"no config argument", []string{"crawl"}, 1, ""},
		{"two config arguments", []string{"crawl", cfg, cfg}, 1, ""},
		{"unknown format", []string{"crawl", "--format", "xml", cfg}, 1, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, tt.args...)
			assert.Equal(t, tt.want, code, stderr)
			assert.Contains(t, stdout, tt.stdout)
		})
	}
}

func TestCrawlOverrides(t *testing.T) {
	srv := demoServer(t)
	cfg := writeConfig(t, "target:\n  baseurl: http://127.0.0.1:1\n  paths: ['/']\n"+
		"ignorerobots: true\nconcurrency: 1\nshaperoot: "+demoshop.ShapesDir()+"\n")
	code, stdout, stderr := runCLI(t, "crawl", cfg, "--base-url", srv.URL, "--concurrency", "2",
		"--group-header", demoshop.GroupHeader, "--format", "json", "--fail-on", "none")
	assert.Equal(t, 0, code, stderr)
	var got struct {
		Pages []struct{ URL, Group, State string }
	}
	require.NoError(t, json.Unmarshal([]byte(stdout), &got))
	groups := map[string]bool{}
	for _, p := range got.Pages {
		assert.Contains(t, p.URL, srv.URL)
		groups[p.Group] = true
	}
	assert.True(t, groups["index"], groups)
	assert.True(t, groups["product"], groups)
}

func TestCrawlFormats(t *testing.T) {
	srv := demoServer(t)
	cfg := demoConfig(t, srv.URL)
	_, stdout, _ := runCLI(t, "crawl", cfg, "--format", "json")
	assert.True(t, json.Valid([]byte(stdout)))
	_, stdout, _ = runCLI(t, "crawl", cfg, "--format", "junit")
	assert.Contains(t, stdout, "<testsuite ")
	_, stdout, _ = runCLI(t, "crawl", cfg, "--format", "github")
	assert.Contains(t, stdout, "::error file=")
	assert.Contains(t, stdout, "product.semanticshape.html,line=")
}

func TestCrawlBaseURLMustBeSchemeAndHost(t *testing.T) {
	cfg := demoConfig(t, "http://127.0.0.1:1")
	for _, base := range []string{"http://127.0.0.1:1/review-42", "http://127.0.0.1:1/?token=abc", "127.0.0.1:1", "ftp://127.0.0.1:1"} {
		code, _, stderr := runCLI(t, "crawl", "--base-url", base, cfg)
		assert.Equal(t, 1, code, base)
		assert.Contains(t, stderr, "--base-url", base)
	}
	for _, base := range []string{"http://127.0.0.1:1", "http://127.0.0.1:1/"} {
		code, _, _ := runCLI(t, "crawl", "--base-url", base, cfg)
		assert.Equal(t, 2, code, base)
	}
}

func TestCrawlTruncatedIsVisibleInEveryFormat(t *testing.T) {
	slow := slowDemoServer(t, 100*time.Millisecond)
	cfg := demoConfig(t, slow.URL)
	want := map[string]string{
		"github": "::error::crawl truncated: max pages reached",
		"junit":  "crawl truncated: max pages reached",
		"json":   `"truncated": true`,
		"text":   "crawl truncated: max pages reached",
	}
	for format, needle := range want {
		code, stdout, stderr := runCLI(t, "crawl", "--max-pages", "1", "--format", format, cfg)
		assert.Equal(t, 2, code, format)
		assert.Contains(t, stdout, needle, format)
		assert.Contains(t, stderr, "crawl truncated", format)
	}
}

func TestCrawlNothingValidatedIsVisible(t *testing.T) {
	srv := demoServer(t)
	noDefault := shapeDir(t, map[string]string{"groups/other.semanticshape.html": longTitleShape})
	cfg := writeConfig(t, "target: "+srv.URL+"/\nignorerobots: true\nconcurrency: 1\nshaperoot: "+noDefault+"\n")
	code, stdout, stderr := runCLI(t, "crawl", "--format", "github", cfg)
	assert.Equal(t, 2, code)
	assert.Contains(t, stdout, "::error::no page was validated")
	assert.Contains(t, stderr, "no page was validated")
}

func TestValidateBaseURLTakesPaths(t *testing.T) {
	srv := demoServer(t)
	list := filepath.Join(t.TempDir(), "pages.txt")
	require.NoError(t, os.WriteFile(list, []byte("# paths\n/\n"), 0o644))
	code, stdout, stderr := runCLI(t, "validate", "--base-url", srv.URL+"/", "--shape-root", demoshop.ShapesDir(),
		"--group-header="+demoshop.GroupHeader, "--format", "json", "--list", list, "/static/style.css")
	assert.Equal(t, 2, code, stderr)
	var got struct {
		Pages []struct{ URL string }
	}
	require.NoError(t, json.Unmarshal([]byte(stdout), &got))
	require.Len(t, got.Pages, 2)
	assert.Equal(t, srv.URL+"/static/style.css", got.Pages[0].URL)
	assert.Equal(t, srv.URL+"/", got.Pages[1].URL)
}

func TestValidateBaseURLRejectsWhatIsNotAPath(t *testing.T) {
	srv := demoServer(t)
	shapes := demoshop.ShapesDir()
	for _, target := range []string{srv.URL + "/", "product/1", "page.html"} {
		code, stdout, stderr := runCLI(t, "validate", "--base-url", srv.URL, "--shape-root", shapes, target)
		assert.Equal(t, 1, code, target)
		assert.Empty(t, stdout, target)
		assert.Contains(t, stderr, "is not a path", target)
	}
	code, _, stderr := runCLI(t, "validate", "--base-url", srv.URL+"/review-42", "--shape-root", shapes, "/")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "scheme://host")
}

func TestRunsReportTheirDuration(t *testing.T) {
	srv := demoServer(t)
	_, stdout, stderr := runCLI(t, "validate", "--shape-root", demoshop.ShapesDir(), "--group-header="+demoshop.GroupHeader, "--format", "json", srv.URL+"/")
	var got struct{ StartedAt string }
	require.NoError(t, json.Unmarshal([]byte(stdout), &got), stderr)
	assert.NotEmpty(t, got.StartedAt)

	_, stdout, _ = runCLI(t, "validate", "--shape-root", demoshop.ShapesDir(), "--group-header="+demoshop.GroupHeader, srv.URL+"/")
	assert.Contains(t, stdout, "Time:      ")

	_, stdout, _ = runCLI(t, "crawl", "--shape-root", demoshop.ShapesDir(), demoConfig(t, srv.URL))
	assert.Contains(t, stdout, "Time:      ")
}

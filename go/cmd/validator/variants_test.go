package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// redirectingSite serves the canonical host "localhost:<port>"; any other host
// or spelling of the path is redirected, in one hop or, when chained, in two.
func redirectingSite(t *testing.T, chained bool) *httptest.Server {
	t.Helper()
	var canonicalHost string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if len(path) > 1 {
			path = strings.TrimSuffix(strings.ToLower(path), "/")
		}
		target := "http://" + canonicalHost + path
		switch {
		case r.Host != canonicalHost && chained && path != r.URL.Path:
			http.Redirect(w, r, "http://"+canonicalHost+r.URL.Path, http.StatusMovedPermanently)
		case r.Host != canonicalHost || path != r.URL.Path:
			http.Redirect(w, r, target, http.StatusMovedPermanently)
		default:
			w.Write([]byte("<html></html>"))
		}
	}))
	t.Cleanup(srv.Close)
	canonicalHost = "localhost:" + strings.Split(srv.URL, ":")[2]
	return srv
}

func TestValidateVariants(t *testing.T) {
	for _, tt := range []struct {
		name    string
		chained bool
		want    int
	}{
		{"every variant in one hop", false, 0},
		{"a variant takes two hops", true, 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := redirectingSite(t, tt.chained)
			canonicalHost := "localhost:" + strings.Split(srv.URL, ":")[2]
			rules := filepath.Join(t.TempDir(), "checks.yaml")
			require.NoError(t, os.WriteFile(rules, []byte(`rules:
  - id: canonical-url
    type: redirect
    from: any
    max-hops: 1
    code: 301
    target: {scheme: http, host: `+canonicalHost+`, lowercase-path: true, strip-trailing-slash: true}
    when: {kind: page}
`), 0o644))
			code, stdout, stderr := runCLI(t, "validate", "--checks", rules, "--variants", "case,slash,host=127.0.0.1:"+strings.Split(srv.URL, ":")[2],
				"--format", "json", "http://"+canonicalHost+"/de/damen")
			assert.Equal(t, tt.want, code, stderr)
			assert.Contains(t, stdout, "http://127.0.0.1:"+strings.Split(srv.URL, ":")[2]+"/DE/DAMEN/")
		})
	}
}

func TestValidateVariantsRejectsUnknownSpelling(t *testing.T) {
	code, _, stderr := runCLI(t, "validate", "--shape-root", t.TempDir(), "--variants", "cases", "http://localhost/")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "unknown variant")
}

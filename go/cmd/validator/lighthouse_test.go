package main

import (
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/foomo/walker/go/internal/lighthouse"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fakeLighthouseBinary(t *testing.T, fixture string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake is a shell script")
	}
	data, err := filepath.Abs(filepath.Join("..", "..", "internal", "lighthouse", "testdata", fixture))
	require.NoError(t, err)
	bin := filepath.Join(t.TempDir(), "lighthouse")
	require.NoError(t, os.WriteFile(bin, []byte(fmt.Sprintf("#!/bin/sh\ncat %s\n", data)), 0o755))
	return bin
}

func TestLighthouseFlagsResolve(t *testing.T) {
	bin := fakeLighthouseBinary(t, "lhr-good.json")
	chrome := fakeLighthouseBinary(t, "lhr-good.json")

	var lf lighthouseFlags
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	lf.register(fs)
	require.NoError(t, fs.Parse([]string{"--lighthouse", bin, "--lighthouse-arg", "--a", "--lighthouse-arg=--b", "--lighthouse-timeout", "90s"}))
	auditor, err := lf.resolve(&browserFlags{chrome: chrome, args: []string{"--no-sandbox"}}, true)
	require.NoError(t, err)
	l, ok := auditor.(*lighthouse.Lighthouse)
	require.True(t, ok)
	assert.Equal(t, bin, l.Path)
	assert.Equal(t, chrome, l.Chrome)
	assert.Equal(t, []string{"--no-sandbox"}, l.ChromeFlags)
	assert.Equal(t, []string{"--a", "--b"}, l.Args)
	assert.Equal(t, 90*time.Second, l.Timeout)
	assert.True(t, l.Insecure)

	none, err := (&lighthouseFlags{}).resolve(&browserFlags{}, false)
	require.NoError(t, err)
	assert.Nil(t, none, "without --lighthouse there is no auditor")

	_, err = (&lighthouseFlags{path: filepath.Join(t.TempDir(), "missing")}).resolve(&browserFlags{}, false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--lighthouse")
}

func TestValidateRunsTheWebVitalsRule(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body>ok</body></html>"))
	}))
	t.Cleanup(srv.Close)
	rules := func(budget string) string {
		file := filepath.Join(t.TempDir(), "checks.yaml")
		require.NoError(t, os.WriteFile(file, []byte("rules:\n  - id: home-vitals\n    type: web-vitals\n    sample: 1\n    max-lcp: "+budget+"\n"), 0o644))
		return file
	}
	bin := fakeLighthouseBinary(t, "lhr-good.json")

	code, stdout, stderr := runCLI(t, "validate", "--checks", rules("2.5s"), "--lighthouse", bin, srv.URL+"/")
	assert.Equal(t, 0, code, stderr+stdout)
	assert.Contains(t, stdout, "vitals: LCP 2.1s")

	code, stdout, _ = runCLI(t, "validate", "--checks", rules("1s"), "--lighthouse", bin, srv.URL+"/")
	assert.Equal(t, 3, code)
	assert.Contains(t, stdout, "LCP 2.1s, at most 1s (mobile)")

	code, stdout, _ = runCLI(t, "validate", "--checks", rules("2.5s"), srv.URL+"/")
	assert.Equal(t, 3, code, "without --lighthouse the rule fails, it does not pass unchecked")
	assert.Contains(t, stdout, "cannot run")

	code, _, stderr = runCLI(t, "validate", "--checks", rules("2.5s"), "--lighthouse", filepath.Join(t.TempDir(), "missing"), srv.URL+"/")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "--lighthouse")
}

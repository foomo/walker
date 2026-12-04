package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderedChecks(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "checks.yaml")
	require.NoError(t, os.WriteFile(path, []byte("rules:\n  - id: hydration\n    type: rendered\n    sources: [{select: h1, text: true}]\n"), 0o644))
	return path
}

func fakeChrome(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "chrome")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755))
	return path
}

func TestRenderedRuleFailsWithoutABrowser(t *testing.T) {
	srv := demoServer(t)
	code, stdout, stderr := runCLI(t, "validate", "--checks", renderedChecks(t), srv.URL+"/")
	assert.Equal(t, 3, code, stderr)
	assert.Contains(t, stdout, "cannot run")
	assert.Contains(t, stdout, "--chrome")
}

func TestRenderedRuleWithABrowser(t *testing.T) {
	srv := demoServer(t)
	same := fakeChrome(t, "curl -s \"$(for a in \"$@\"; do last=$a; done; echo $last)\"")
	code, stdout, stderr := runCLI(t, "validate", "--checks", renderedChecks(t), "--chrome", same, srv.URL+"/")
	assert.Equal(t, 0, code, stdout+stderr)

	changed := fakeChrome(t, `echo '<html><body><h1>after the scripts</h1></body></html>'`)
	code, stdout, _ = runCLI(t, "validate", "--checks", renderedChecks(t), "--chrome", changed, srv.URL+"/")
	assert.Equal(t, 3, code)
	assert.Contains(t, stdout, "only exists after rendering")
}

func TestUnknownChromeIsAUsageError(t *testing.T) {
	srv := demoServer(t)
	code, _, stderr := runCLI(t, "validate", "--checks", renderedChecks(t), "--chrome", "/nonexistent/chrome", srv.URL+"/")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "chrome")
}

func TestRenderedRuleWithLightpanda(t *testing.T) {
	srv := demoServer(t)
	changed := fakeChrome(t, `echo '<html><body><h1>after the scripts</h1></body></html>'`)
	code, stdout, _ := runCLI(t, "validate", "--checks", renderedChecks(t), "--lightpanda", changed, srv.URL+"/")
	assert.Equal(t, 3, code)
	assert.Contains(t, stdout, "only exists after rendering")

	code, _, stderr := runCLI(t, "validate", "--checks", renderedChecks(t), "--lightpanda", changed, "--chrome", changed, srv.URL+"/")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "exclude each other")
}

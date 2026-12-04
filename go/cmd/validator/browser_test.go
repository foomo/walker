package main

import (
	"github.com/foomo/walker/go/internal/render"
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

func TestParseViewport(t *testing.T) {
	got, err := parseViewport("390x844")
	require.NoError(t, err)
	assert.Equal(t, render.Viewport{Width: 390, Height: 844}, got)
	for _, bad := range []string{"390", "0x844", "ax1", "390x", "-1x5", "390x844x2", ""} {
		_, err := parseViewport(bad)
		require.Error(t, err, bad)
		assert.Contains(t, err.Error(), "WxH", bad)
	}
}

func TestRenderViewportFlag(t *testing.T) {
	srv := demoServer(t)
	echo := fakeChrome(t, `printf '<html><body><h1>'; for a in "$@"; do case $a in --window-size*) printf '[%s]' "$a";; esac; done; printf '</h1></body></html>'`)
	code, stdout, stderr := runCLI(t, "validate", "--checks", renderedChecks(t), "--chrome", echo, "--render-viewport", "390x844", srv.URL+"/")
	assert.Equal(t, 3, code, stderr)
	assert.Contains(t, stdout, "[--window-size=390,844]")

	code, _, stderr = runCLI(t, "validate", "--checks", renderedChecks(t), "--lightpanda", echo, "--render-viewport", "390x844", srv.URL+"/")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "--render-viewport needs --chrome")

	code, _, stderr = runCLI(t, "validate", "--checks", renderedChecks(t), "--render-viewport", "390x844", srv.URL+"/")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "--render-viewport needs --chrome")

	code, _, stderr = runCLI(t, "validate", "--checks", renderedChecks(t), "--chrome", echo, "--render-viewport", "big", srv.URL+"/")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "WxH")
}

func TestParseViewportIsLenient(t *testing.T) {
	for _, ok := range []string{"390x844", "390X844", " 390 x 844 "} {
		got, err := parseViewport(ok)
		require.NoError(t, err, ok)
		assert.Equal(t, render.Viewport{Width: 390, Height: 844}, got, ok)
	}
}

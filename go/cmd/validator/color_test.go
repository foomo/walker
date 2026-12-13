package main

import (
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestColorEnabled(t *testing.T) {
	terminal := func(io.Writer) bool { return true }
	pipe := func(io.Writer) bool { return false }
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	tests := []struct {
		name     string
		mode     string
		output   string
		env      map[string]string
		terminal func(io.Writer) bool
		want     bool
		wantErr  bool
	}{
		{"auto on a terminal", "auto", "", nil, terminal, true, false},
		{"auto in a pipe", "auto", "", nil, pipe, false, false},
		{"auto writing to a file", "auto", "report.txt", nil, terminal, false, false},
		{"auto with NO_COLOR", "auto", "", map[string]string{"NO_COLOR": "1"}, terminal, false, false},
		{"auto with a dumb terminal", "auto", "", map[string]string{"TERM": "dumb"}, terminal, false, false},
		{"always, even in a pipe", "always", "", nil, pipe, true, false},
		{"always beats NO_COLOR, it was asked for", "always", "", map[string]string{"NO_COLOR": "1"}, pipe, true, false},
		{"never on a terminal", "never", "", nil, terminal, false, false},
		{"unknown mode", "sometimes", "", nil, terminal, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mode, err := parseColorMode(tt.mode)
			assert.Equal(t, tt.wantErr, err != nil)
			if err == nil {
				assert.Equal(t, tt.want, mode.enabled(&bytes.Buffer{}, tt.output, env(tt.env), tt.terminal))
			}
		})
	}
}

func TestColorFlag(t *testing.T) {
	srv := demoServer(t)
	spec := specDir(t, false, passingCheck)
	page := srv.URL + "/"

	code, stdout, stderr := runCLI(t, "validate", "--spec", spec, "--color", "always", page)
	assert.Equal(t, 0, code, stderr)
	assert.Contains(t, stdout, "\x1b[32m  • ✅ group-header [Req-9.1]\x1b[0m")

	_, stdout, _ = runCLI(t, "validate", "--spec", spec, "--color", "never", page)
	assert.NotContains(t, stdout, "\x1b[")
	assert.Contains(t, stdout, "  • ✅ group-header [Req-9.1]")

	_, stdout, _ = runCLI(t, "validate", "--spec", spec, page)
	assert.NotContains(t, stdout, "\x1b[", "auto, and the test's stdout is a buffer")

	_, stdout, _ = runCLI(t, "validate", "--spec", spec, "--color", "always", "--format", "json", page)
	assert.NotContains(t, stdout, "\x1b[", "only the text report has colors")

	code, _, stderr = runCLI(t, "validate", "--spec", spec, "--color", "sometimes", page)
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "--color")
}

func TestColorFlagOnCrawl(t *testing.T) {
	srv := demoServer(t)
	bare := writeConfig(t, "target: "+srv.URL+"/\nignorerobots: true\nconcurrency: 1\n")
	code, stdout, stderr := runCLI(t, "crawl", "--spec", specDir(t, false, failingCheck), "--color", "always", bare)
	assert.Equal(t, 3, code, stderr)
	assert.Contains(t, stdout, "\x1b[31m  • ❌ hsts [Req-01.1]")
}

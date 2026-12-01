package sitecheck

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoad_ParsesHostsDecisionsAndRules(t *testing.T) {
	r, err := Load([]byte(`
ownhosts: ["manor.ch", "*.manor.ch"]
hosts: [www.manor.ch]
probes:
  - https://www.manor.ch/sitemap.xml
decisions:
  preload: false
  http3: true
rules:
  - id: hsts-present
    ref: AC-01.1
    type: header
    name: Strict-Transport-Security
    count: 1
    value: {regex: '^max-age=(\d+)', min: 31536000}
  - id: no-mixed-content
    type: subresource-scheme
    forbid: http
    severity: warning
`))
	require.NoError(t, err)
	assert.Equal(t, []string{"manor.ch", "*.manor.ch"}, r.OwnHosts)
	assert.Equal(t, []string{"www.manor.ch"}, r.Hosts)
	assert.Equal(t, []string{"https://www.manor.ch/sitemap.xml"}, r.Probes)
	assert.Equal(t, map[string]bool{"preload": false, "http3": true}, r.Decisions)
	require.Len(t, r.List, 2)
	assert.Equal(t, "hsts-present", r.List[0].ID)
	assert.Equal(t, "AC-01.1", r.List[0].Ref)
	assert.Equal(t, 1, *r.List[0].Count)
	assert.Equal(t, 31536000, *r.List[0].Value.Min)
	assert.Equal(t, "warning", r.List[1].Severity)
}

func TestLoad_Lint(t *testing.T) {
	header := "rules:\n  - id: a\n    type: header\n    name: X\n    count: 1\n"
	tests := []struct {
		name string
		src  string
		line int
		msg  string
	}{
		{"unknown top level key", "foo: 1\n", 1, "foo"},
		{"unknown rule key", header + "    bogus: 1\n", 6, "bogus"},
		{"unknown type", "rules:\n  - id: a\n    type: nope\n", 3, `unknown type "nope"`},
		{"missing id", "rules:\n  - type: header\n    name: X\n    count: 1\n", 2, "id is required"},
		{"duplicate id", header + "  - id: a\n    type: header\n    name: X\n    count: 1\n", 6, `duplicate id "a"`},
		{"bad severity", header + "    severity: fatal\n", 6, `unknown severity "fatal"`},
		{"bad regex", "rules:\n  - id: a\n    type: header\n    name: X\n    value: {regex: '('}\n", 5, "regex"},
		{"unknown decision", header + "    enabled-if: preload\n", 6, `unknown decision "preload"`},
		{"header without condition", "rules:\n  - id: a\n    type: header\n    name: X\n", 2, "needs one of count, value, contains, absent-text"},
		{"header without name", "rules:\n  - id: a\n    type: header\n    count: 1\n", 2, "name is required"},
		{"proto without expect", "rules:\n  - id: a\n    type: proto\n", 2, "expect is required"},
		{"bad scope", header + "    scope: galaxy\n", 6, `unknown scope "galaxy"`},
		{"bad when hop", header + "    when: {hop: sideways}\n", 6, `unknown hop "sideways"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load([]byte(tt.src))
			var lint LintErrors
			require.True(t, errors.As(err, &lint), "want LintErrors, got %v", err)
			for _, e := range lint {
				if e.Line == tt.line && strings.Contains(e.Message, tt.msg) {
					return
				}
			}
			t.Fatalf("no lint error at line %d containing %q in %v", tt.line, tt.msg, lint)
		})
	}
}

func TestLoadFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "checks.yaml")
	require.NoError(t, os.WriteFile(file, []byte("rules:\n  - id: a\n    type: status\n    expect: 200\n"), 0o644))
	r, err := LoadFile(file)
	require.NoError(t, err)
	assert.Len(t, r.List, 1)

	_, err = LoadFile(filepath.Join(t.TempDir(), "gone.yaml"))
	assert.ErrorIs(t, err, fs.ErrNotExist)

	require.NoError(t, os.WriteFile(file, []byte("rules:\n  - id: a\n    type: nope\n"), 0o644))
	_, err = LoadFile(file)
	require.Error(t, err)
	assert.Contains(t, err.Error(), file)
	assert.Contains(t, err.Error(), `unknown type "nope"`)
}

package sitecheck

import (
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
ownhosts: ["example.com", "*.example.com"]
hosts: [www.example.com]
probes:
  - https://www.example.com/sitemap.xml
decisions:
  preload: false
  http3: true
rules:
  - id: hsts-present
    tags: [Req-01.1]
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
	assert.Equal(t, []string{"example.com", "*.example.com"}, r.OwnHosts)
	assert.Equal(t, []string{"www.example.com"}, r.Hosts)
	assert.Equal(t, []string{"https://www.example.com/sitemap.xml"}, r.Probes)
	assert.Equal(t, map[string]bool{"preload": false, "http3": true}, r.Decisions)
	require.Len(t, r.List, 2)
	assert.Equal(t, "hsts-present", r.List[0].ID)
	assert.Equal(t, []string{"Req-01.1"}, []string(r.List[0].Tags))
	assert.Equal(t, 1, *r.List[0].Count)
	assert.Equal(t, 31536000, *r.List[0].Value.Min)
	assert.Equal(t, "warning", r.List[1].Severity)
}

func TestLoad_Tags(t *testing.T) {
	r, err := Load([]byte("rules:\n  - id: hsts\n    tags: [Req-01.1, Req-01.2, security]\n    type: status\n    expect: 200\n"))
	require.NoError(t, err)
	assert.Equal(t, []string{"Req-01.1", "Req-01.2", "security"}, []string(r.List[0].Tags))

	r, err = Load([]byte("rules:\n  - id: a\n    tags: security\n    type: status\n    expect: 200\n"))
	require.NoError(t, err)
	assert.Equal(t, []string{"security"}, []string(r.List[0].Tags), "one tag may be written without brackets")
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
		{"ref is gone, tags took its place", header + "    ref: Req-01.1\n", 6, "ref is not a key any more, use tags"},
		{"empty tag", header + "    tags: [a, '']\n", 6, "tags must not be empty"},
		{"blank tag", header + "    tags: ['  ']\n", 6, "tags must not be empty"},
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
		{"tls version that does not exist", "rules:\n  - id: a\n    type: tls\n    accept: [\"1.4\"]\n", 2, `unknown TLS version "1.4"`},
		{"certificate that checks nothing", "rules:\n  - id: a\n    type: certificate\n", 2, "needs one of verify, names, min-days"},
		{"value min above max", header[:len(header)-len("    count: 1\n")] + "    value: {regex: '(\\d+)', min: 10, max: 5}\n", 5, "min is above max"},
		{"value max without regex", header[:len(header)-len("    count: 1\n")] + "    value: {max: 5}\n", 5, "max needs a regex"},
		{"bad when url", header + "    when: {url: '('}\n", 6, "url regex"},
		{"bad when not-url", header + "    when: {not-url: '('}\n", 6, "not-url regex"},
		{"when header without name", header + "    when: {header: [{regex: x}]}\n", 6, "name is required"},
		{"when header with two tests", header + "    when: {header: [{name: A, regex: x, absent: true}]}\n", 6, "only one of regex, not-regex, absent"},
		{"when header with no test", header + "    when: {header: [{name: A}]}\n", 6, "needs one of regex, not-regex, absent"},
		{"when header bad regex", header + "    when: {header: [{name: A, regex: '('}]}\n", 6, "regex:"},
		{"own without ownhosts", header + "    when: {own: true}\n", 6, "own needs ownhosts"},
		{"attr on a header rule", header + "    attr: href\n", 6, "attr is only for subresource, robots and cross-page rules"},
		{"bound without capture group", "rules:\n  - id: a\n    type: header\n    name: X\n    value: {regex: 'max-age=\\d+', max: 300}\n", 5, "max needs a capture group"},
		{"min without capture group", "rules:\n  - id: a\n    type: header\n    name: X\n    value: {regex: 'max-age=\\d+', min: 3}\n", 5, "min needs a capture group"},
		{"bad when hop", header + "    when: {hop: sideways}\n", 6, `unknown hop "sideways"`},
		{"ownhosts glob", "ownhosts:\n  - 'www[.example.com'\n" + header, 1, `ownhosts: invalid glob "www[.example.com"`},
		{"when host glob", header + "    when: {host: 'www[.example.com'}\n", 6, `host: invalid glob "www[.example.com"`},
		{"allow-origins glob", "rules:\n  - id: a\n    type: web-vitals\n    sample: 1\n    allow-origins: ['cdn[.example.com']\n", 5, `invalid glob "cdn[.example.com"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load([]byte(tt.src))
			var lint LintErrors
			require.ErrorAs(t, err, &lint, "want LintErrors, got %v", err)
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
	require.ErrorIs(t, err, fs.ErrNotExist)

	require.NoError(t, os.WriteFile(file, []byte("rules:\n  - id: a\n    type: nope\n"), 0o644))
	_, err = LoadFile(file)
	require.Error(t, err)
	assert.Contains(t, err.Error(), file)
	assert.Contains(t, err.Error(), `unknown type "nope"`)
}

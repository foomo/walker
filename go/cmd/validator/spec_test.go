package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/foomo/walker/go/internal/demoshop"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	passingCheck = "rules:\n  - id: group-header\n    tags: [AC-9.1]\n    type: header\n    name: " + demoshop.GroupHeader + "\n    count: 1\n"
	failingCheck = "rules:\n  - id: hsts\n    tags: [AC-01.1]\n    type: header\n    name: Strict-Transport-Security\n    count: 1\n"
)

// specDir is a spec directory: the demo shop's shapes if withShapes, and the checks
func specDir(t *testing.T, withShapes bool, checks string) string {
	t.Helper()
	dir := t.TempDir()
	if withShapes {
		require.NoError(t, os.CopyFS(filepath.Join(dir, "shapes"), os.DirFS(demoshop.ShapesDir())))
	}
	if checks != "" {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "checks.yaml"), []byte(checks), 0o644))
	}
	return dir
}

func checksFile(t *testing.T, src string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "rules.yaml")
	require.NoError(t, os.WriteFile(file, []byte(src), 0o644))
	return file
}

func TestValidateSpecAndChecks(t *testing.T) {
	srv := demoServer(t)
	page := srv.URL + "/"
	groupHeader := "--group-header=" + demoshop.GroupHeader
	probeSpec := specDir(t, false, "probes: ["+srv.URL+"/gone]\nrules:\n  - id: gone\n    type: status\n    expect: 404\n    when: {kind: probe}\n")
	lintSpec := specDir(t, true, "rules:\n  - id: a\n    type: nope\n")

	tests := []struct {
		name   string
		args   []string
		want   int
		stdout string
		stderr string
	}{
		{"shapes and a passing check", []string{"validate", "--spec", specDir(t, true, passingCheck), groupHeader, page}, 0, "pages 1, validated 1, skipped 0", ""},
		{"shapes and a failing check", []string{"validate", "--spec", specDir(t, true, failingCheck), groupHeader, page}, 3, "check error hsts [AC-01.1]", ""},
		{"fail-on none reports but passes", []string{"validate", "--spec", specDir(t, true, failingCheck), groupHeader, "--fail-on", "none", page}, 0, "check error hsts", ""},
		{"only checks, passing", []string{"validate", "--spec", specDir(t, false, passingCheck), page}, 0, "checked 1", ""},
		{"only checks, failing", []string{"validate", "--spec", specDir(t, false, failingCheck), page}, 3, "check error hsts", ""},
		{"--checks without a spec", []string{"validate", "--checks", checksFile(t, failingCheck), page}, 3, "check error hsts", ""},
		{"probes need no page", []string{"validate", "--spec", probeSpec}, 0, "checked 1", ""},
		{"explicit shape root wins over the spec", []string{"validate", "--spec", specDir(t, true, passingCheck), "--shape-root", failingShapeRoot(t), page}, 3, "failed:", ""},
		{"empty spec", []string{"validate", "--spec", t.TempDir(), page}, 1, "", "neither"},
		{"missing spec dir", []string{"validate", "--spec", filepath.Join(t.TempDir(), "nope"), page}, 1, "", ""},
		{"lint error in the checks", []string{"validate", "--spec", lintSpec, page}, 1, "", "checks.yaml"},
		{"nothing to check with", []string{"validate", page}, 1, "", "--spec"},
		{"no targets and no probes", []string{"validate", "--spec", specDir(t, true, passingCheck)}, 1, "", "no pages"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, tt.args...)
			assert.Equal(t, tt.want, code, stderr)
			assert.Contains(t, stdout, tt.stdout)
			assert.Contains(t, stderr, tt.stderr)
		})
	}
}

func TestValidateSpecReportsTheRules(t *testing.T) {
	srv := demoServer(t)
	spec := specDir(t, true, failingCheck)

	_, stdout, stderr := runCLI(t, "validate", "--spec", spec, "--format", "json", srv.URL+"/")
	var doc struct {
		Rules []struct {
			ID   string
			Tags []string
		} `json:"rules"`
	}
	require.NoError(t, json.Unmarshal([]byte(stdout), &doc), stderr)
	require.Len(t, doc.Rules, 1)
	assert.Equal(t, []string{"AC-01.1"}, doc.Rules[0].Tags)

	_, stdout, _ = runCLI(t, "validate", "--spec", spec, "--format", "junit", srv.URL+"/")
	assert.Contains(t, stdout, "hsts [AC-01.1]")
}

func TestCrawlSpecAndChecks(t *testing.T) {
	srv := demoServer(t)
	bare := writeConfig(t, "target: "+srv.URL+"/\nignorerobots: true\nconcurrency: 1\n")
	probeSpec := specDir(t, false, "probes: ["+srv.URL+"/gone]\nrules:\n  - id: gone\n    type: status\n    expect: 404\n    when: {kind: probe}\n")
	withKey := writeConfig(t, "target: "+srv.URL+"/\nignorerobots: true\nconcurrency: 1\nchecks: "+checksFile(t, failingCheck)+"\n")

	tests := []struct {
		name   string
		args   []string
		want   int
		stdout string
		stderr string
	}{
		{"checks only, passing", []string{"crawl", "--spec", specDir(t, false, passingCheck), bare}, 0, "checked", ""},
		{"checks only, failing", []string{"crawl", "--spec", specDir(t, false, failingCheck), bare}, 3, "check error hsts [AC-01.1]", ""},
		{"--checks flag", []string{"crawl", "--checks", checksFile(t, failingCheck), bare}, 3, "check error hsts", ""},
		{"the checks key of the config", []string{"crawl", withKey}, 3, "check error hsts", ""},
		{"probes are fetched after the crawl", []string{"crawl", "--spec", probeSpec, bare}, 0, srv.URL + "/gone", ""},
		{"empty spec", []string{"crawl", "--spec", t.TempDir(), bare}, 1, "", "neither"},
		{"lint error in the checks", []string{"crawl", "--spec", specDir(t, false, "rules:\n  - id: a\n    type: nope\n"), bare}, 1, "", "checks.yaml"},
		{"still needs shapes or checks", []string{"crawl", bare}, 1, "", "--spec"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, tt.args...)
			assert.Equal(t, tt.want, code, stderr)
			assert.Contains(t, stdout, tt.stdout)
			assert.Contains(t, stderr, tt.stderr)
		})
	}
}

func TestValidateProbesTheHostsOfTheSpec(t *testing.T) {
	srv := demoServer(t)
	tlsSrv := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(tlsSrv.Close)
	host := strings.TrimPrefix(tlsSrv.URL, "https://")
	rules := "hosts: [" + host + "]\nrules:\n  - id: tls\n    tags: [AC-03.1]\n    type: tls\n    accept: ['1.2', '1.3']\n    refuse: ['1.0', '1.1']\n"

	code, stdout, stderr := runCLI(t, "validate", "--spec", specDir(t, false, rules), srv.URL+"/")
	assert.Equal(t, 0, code, stdout+stderr)
	assert.Contains(t, stdout, "host "+host)
	assert.Contains(t, stdout, "hosts 1, failed 0, not checked 0")

	down := "hosts: ['127.0.0.1:1']\nrules:\n  - id: tls\n    tags: [AC-03.1]\n    type: tls\n    accept: ['1.2']\n"
	code, stdout, stderr = runCLI(t, "validate", "--spec", specDir(t, false, down), srv.URL+"/")
	assert.Equal(t, 3, code, stderr)
	assert.Contains(t, stdout, "cannot connect to 127.0.0.1:1")

	code, stdout, _ = runCLI(t, "validate", "--spec", specDir(t, false, down), "--format", "junit", srv.URL+"/")
	assert.Equal(t, 3, code)
	assert.Contains(t, stdout, "tls [AC-03.1]")
	assert.Contains(t, stdout, "1 findings on 1 hosts")
}

func TestCrawlProbesTheHostsOfTheSpec(t *testing.T) {
	srv := demoServer(t)
	bare := writeConfig(t, "target: "+srv.URL+"/\nignorerobots: true\nconcurrency: 1\n")
	down := "hosts: ['127.0.0.1:1']\nrules:\n  - id: tls\n    type: tls\n    accept: ['1.2']\n"
	code, stdout, stderr := runCLI(t, "crawl", "--spec", specDir(t, false, down), bare)
	assert.Equal(t, 3, code, stderr)
	assert.Contains(t, stdout, "host 127.0.0.1:1")
}

const taggedSpecChecks = "rules:\n" +
	"  - {id: hsts, tags: [security], type: header, name: Strict-Transport-Security, count: 1}\n" +
	"  - {id: group-header, tags: [basic], type: header, name: " + demoshop.GroupHeader + ", count: 1}\n"

func TestValidateRunsOnlyTheTagsAsked(t *testing.T) {
	srv := demoServer(t)
	spec := specDir(t, true, taggedSpecChecks) // with the demo shop's shapes
	page := srv.URL + "/"
	group := "--group-header=" + demoshop.GroupHeader

	tests := []struct {
		name     string
		args     []string
		want     int
		in, out  []string
		inStderr string
	}{
		{"a tag that passes", []string{"--tag", "basic"}, 0, []string{"check ok group-header [basic]"}, []string{"hsts", "html/head"}, ""},
		{"a tag that fails", []string{"--tag", "security"}, 3, []string{"check error hsts [security]"}, []string{"group-header", "html/head"}, ""},
		{"several tags", []string{"--tag", "basic", "--tag", "security"}, 3, []string{"check ok group-header", "check error hsts"}, nil, ""},
		{"skip a tag", []string{"--skip-tag", "security"}, 0, []string{"check ok group-header", "html/head"}, []string{"hsts"}, ""},
		{"skip wins", []string{"--tag", "basic", "--tag", "security", "--skip-tag", "security"}, 0, []string{"check ok group-header"}, []string{"hsts"}, ""},
		{"no flag runs everything", nil, 3, []string{"check ok group-header", "check error hsts", "html/head"}, nil, ""},
		{"a tag nobody has", []string{"--tag", "securty"}, 1, nil, nil, `no rule has the tag "securty"`},
		{"a skipped tag nobody has only warns", []string{"--skip-tag", "securty"}, 3, []string{"check error hsts"}, nil, "securty"},
		{"nothing left", []string{"--tag", "basic", "--skip-tag", "basic"}, 1, nil, nil, "no rule is left"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"validate", "--spec", spec, group, page}, tt.args...)
			code, stdout, stderr := runCLI(t, args...)
			assert.Equal(t, tt.want, code, stdout+stderr)
			for _, s := range tt.in {
				assert.Contains(t, stdout, s)
			}
			for _, s := range tt.out {
				assert.NotContains(t, stdout, s)
			}
			assert.Contains(t, stderr, tt.inStderr)
		})
	}
}

func TestValidateTagNeedsChecks(t *testing.T) {
	srv := demoServer(t)
	shapesOnly := specDir(t, true, "")
	code, _, stderr := runCLI(t, "validate", "--spec", shapesOnly, "--tag", "security", srv.URL+"/")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "--tag")

	code, _, stderr = runCLI(t, "validate", "--spec", shapesOnly, "--skip-tag", "security", srv.URL+"/")
	assert.NotEqual(t, 1, code, "skipping from shapes only is a no-op, not a usage error: "+stderr)
}

func TestCrawlRunsOnlyTheTagsAsked(t *testing.T) {
	srv := demoServer(t)
	bare := writeConfig(t, "target: "+srv.URL+"/\nignorerobots: true\nconcurrency: 1\n")
	spec := specDir(t, false, taggedSpecChecks)

	code, stdout, stderr := runCLI(t, "crawl", "--spec", spec, "--tag", "basic", bare)
	assert.Equal(t, 0, code, stdout+stderr)
	assert.NotContains(t, stdout, "hsts")

	code, stdout, _ = runCLI(t, "crawl", "--spec", spec, "--tag", "security", bare)
	assert.Equal(t, 3, code)
	assert.Contains(t, stdout, "check error hsts [security]")

	code, _, stderr = runCLI(t, "crawl", "--spec", spec, "--tag", "nope", bare)
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, `no rule has the tag "nope"`)
}

func TestCrawlTagLeavesOutTheShapesOfTheConfig(t *testing.T) {
	srv := demoServer(t)
	cfg := demoConfig(t, srv.URL) // names the demo shop's shaperoot
	spec := specDir(t, false, taggedSpecChecks)

	_, stdout, _ := runCLI(t, "crawl", cfg, "--spec", spec, "--skip-tag", "security", "--format", "json")
	assert.Contains(t, stdout, `"validated"`, "skipping a tag keeps the shapes of the config")
	assert.NotContains(t, stdout, `"checked": 0`)

	code, stdout, stderr := runCLI(t, "crawl", cfg, "--spec", spec, "--tag", "basic")
	assert.Equal(t, 0, code, stdout+stderr)
	assert.NotContains(t, stdout, "html/head", "a tag selection validates no shapes")
	assert.Contains(t, stdout, "validated 0")
}

func TestValidateTagsSelectShapeElements(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head></head><body><h1>x</h1><img src="/a.jpg"></body></html>`))
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "shapes"), 0o755))
	shape := `<html><head></head><body>
		<val:selector for="img:not([alt])" forbidden tags="AC-62.1"/>
		<h1 val:forbidden val:tags="AC-65.1"/>
	</body></html>`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shapes", "default.semanticshape.html"), []byte(shape), 0o644))

	code, stdout, stderr := runCLI(t, "validate", "--spec", dir, "--tag", "AC-62.1", srv.URL+"/")
	assert.Equal(t, 3, code, stdout+stderr)
	assert.Contains(t, stdout, "occurrence [AC-62.1]")
	assert.NotContains(t, stdout, "AC-65.1")
	assert.Contains(t, stdout, "no score")

	code, stdout, _ = runCLI(t, "validate", "--spec", dir, "--skip-tag", "AC-62.1", srv.URL+"/")
	assert.Equal(t, 3, code)
	assert.Contains(t, stdout, "[AC-65.1]")
	assert.NotContains(t, stdout, "AC-62.1")

	code, _, stderr = runCLI(t, "validate", "--spec", dir, "--tag", "nope", srv.URL+"/")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, `no rule has the tag "nope", the tags are: AC-62.1, AC-65.1`)
}

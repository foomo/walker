package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	confComplexTarget = `
---
target:
  baseurl: https://www.bestbytes.de
  paths:
    - /projects
    - /
concurrency: 1
ignoreallqueries: true
depth: 4
paging: false
agent: foomo-walker
addr: ":3001"
shaperoot: shapes/bestbytes
...
`
	confComplexMinimal = `
---
target: https://www.bestbytes.de
...
`
	confComplexMinimalPath = `
---
target: https://www.bestbytes.de/foo
...
`
)

func TestLoad(t *testing.T) {
	cnf, errCnf := Load([]byte(confComplexTarget))
	require.NoError(t, errCnf)
	assert.Equal(t, "https://www.bestbytes.de", cnf.Target.BaseURL)

	cnf, errCnf = Load([]byte(confComplexMinimal))
	require.NoError(t, errCnf)
	assert.Equal(t, "https://www.bestbytes.de", cnf.Target.BaseURL)
	assert.Equal(t, []string{"/"}, cnf.Target.Paths)

	cnf, errCnf = Load([]byte(confComplexMinimalPath))
	require.NoError(t, errCnf)
	assert.Equal(t, "https://www.bestbytes.de", cnf.Target.BaseURL)
	assert.Equal(t, []string{"/foo"}, cnf.Target.Paths)
}

func TestLoadInterval(t *testing.T) {
	cnf, errCnf := Load([]byte("target: https://www.bestbytes.de\ninterval: 24h\noffset: 3h30m\n"))
	require.NoError(t, errCnf)
	assert.Equal(t, 24*time.Hour, cnf.Interval)
	assert.Equal(t, 3*time.Hour+30*time.Minute, cnf.Offset)

	cnf, errCnf = Load([]byte(confComplexMinimal))
	require.NoError(t, errCnf)
	assert.Equal(t, time.Duration(0), cnf.Interval)

	for _, invalid := range []string{
		"interval: -1h",
		"interval: 1h\noffset: 1h",
		"interval: 1h\noffset: -1m",
		"offset: 1h",
		"interval: nonsense",
	} {
		_, errCnf = Load([]byte("target: https://www.bestbytes.de\n" + invalid + "\n"))
		assert.Error(t, errCnf, invalid)
	}
}

func TestGetResolvesShapeRoot(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "sites", "shop.yaml")
	require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))

	// relative to the config file, not to the working directory
	require.NoError(t, os.WriteFile(file, []byte("target: https://example.com\nshaperoot: ../shapes\n"), 0o644))
	conf, err := Get(file)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "shapes"), conf.ShapeRoot)

	// absolute stays
	require.NoError(t, os.WriteFile(file, []byte("target: https://example.com\nshaperoot: /srv/shapes\n"), 0o644))
	conf, err = Get(file)
	require.NoError(t, err)
	assert.Equal(t, "/srv/shapes", conf.ShapeRoot)
}

func TestGetResolvesChecks(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "sites", "shop.yaml")
	require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))

	require.NoError(t, os.WriteFile(file, []byte("target: https://example.com\nchecks: ../rules/checks.yaml\n"), 0o644))
	conf, err := Get(file)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "rules", "checks.yaml"), conf.Checks)

	require.NoError(t, os.WriteFile(file, []byte("target: https://example.com\nchecks: /srv/checks.yaml\n"), 0o644))
	conf, err = Get(file)
	require.NoError(t, err)
	assert.Equal(t, "/srv/checks.yaml", conf.Checks)

	conf, err = Load([]byte("target: https://example.com\n"))
	require.NoError(t, err)
	assert.Empty(t, conf.Checks)
}

func TestLoadTarget(t *testing.T) {
	for name, tc := range map[string]struct {
		yaml    string
		baseURL string
		paths   []string
		err     string
	}{
		"mapping":                  {"target:\n  baseurl: https://example.com\n  paths:\n    - /a\n    - /b\n", "https://example.com", []string{"/a", "/b"}, ""},
		"keys in any case":         {"target:\n  BaseURL: https://example.com\n  Paths: [/a]\n", "https://example.com", []string{"/a"}, ""},
		"mapping, no paths":        {"target:\n  baseurl: https://example.com/shop\n", "https://example.com", []string{"/shop"}, ""},
		"empty paths":              {"target:\n  baseurl: https://example.com/shop\n  paths: []\n", "https://example.com", []string{"/shop"}, ""},
		"paths as yaml reads them": {"target:\n  baseurl: https://example.com\n  paths: [/a, 1, 1.50, true]\n", "https://example.com", []string{"/a", "1", "1.5", "true"}, ""},
		"aliases":                  {"site: &site https://example.com\nstart: &start [/a]\ntarget:\n  baseurl: *site\n  paths: *start\n", "https://example.com", []string{"/a"}, ""},
		"quoted url":               {"target: \"https://example.com\"\n", "https://example.com", []string{"/"}, ""},
		"number":                   {"target: 123\n", "", nil, "target base url must not be empty"},
		"list":                     {"target: [https://example.com]\n", "", nil, "target base url must not be empty"},
		"no target":                {"depth: 1\n", "", nil, "target base url must not be empty"},
		"baseurl number":           {"target:\n  baseurl: 1\n", "", nil, "illegal type for target.BaseURL"},
		"baseurl empty":            {"target:\n  baseurl:\n", "", nil, "illegal type for target.BaseURL"},
		"paths string":             {"target:\n  baseurl: https://example.com\n  paths: /a\n", "", nil, "illegal type for target.Paths"},
		"key twice":                {"target:\n  baseurl: https://example.com\n  baseurl: https://example.org\n", "", nil, `mapping key "baseurl" already defined at line 2`},
		"bad url":                  {"target: \"https://exa mple.com\"\n", "", nil, "target/target.baseurl can not be parsed: "},
	} {
		t.Run(name, func(t *testing.T) {
			conf, err := Load([]byte(tc.yaml))
			if tc.err != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.err)
				assert.Nil(t, conf)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, Target{BaseURL: tc.baseURL, Paths: tc.paths}, conf.Target)
		})
	}
}

func TestLoadDefaults(t *testing.T) {
	conf, err := Load([]byte("target: https://example.com\n"))
	require.NoError(t, err)
	assert.Equal(t, &Config{
		Concurrency: 2,
		Addr:        ":3001",
		UseCookies:  true,
		Agent:       "foomo-walker",
		Target:      Target{BaseURL: "https://example.com", Paths: []string{"/"}},
	}, conf)

	conf, err = Load([]byte("target: https://example.com\nusecookies: false\nconcurrency: 7\nignore: [/a]\nignorequerieswith: [q]\ngroupheader: x-group\nchecks: checks.yaml\n"))
	require.NoError(t, err)
	assert.False(t, conf.UseCookies)
	assert.Equal(t, 7, conf.Concurrency)
	assert.Equal(t, []string{"/a"}, conf.Ignore)
	assert.Equal(t, []string{"q"}, conf.IgnoreQueriesWith)
	assert.Equal(t, "x-group", conf.GroupHeader)
	assert.Equal(t, "checks.yaml", conf.Checks)
}

func TestLoadNullDocument(t *testing.T) {
	for _, doc := range []string{"", "~\n", "null\n", "--- ~\n"} {
		conf, err := Load([]byte(doc))
		require.ErrorContains(t, err, "target base url must not be empty", doc)
		assert.Nil(t, conf)
	}
}

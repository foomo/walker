package check_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/foomo/walker/go/check"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const taggedShape = `<html><head></head><body>
	<val:selector for="img:not([alt])" forbidden tags="Req-62.1"/>
	<h1 val:forbidden val:tags="Req-65.1 req-10"/>
</body></html>`

const imagePage = `<html><head></head><body><h1>x</h1><img src="/a.jpg"><img src="/b.jpg" alt="b"></body></html>`

func pageServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func shapeSpec(t *testing.T, shape, checks string) *check.Spec {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "shapes"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shapes", "default.semanticshape.html"), []byte(shape), 0o644))
	if checks != "" {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "checks.yaml"), []byte(checks), 0o644))
	}
	spec, err := check.Load(dir)
	require.NoError(t, err)
	return spec
}

func shapeTags(res *check.Result) map[string][]string {
	out := map[string][]string{}
	for _, p := range res.Pages {
		for _, f := range p.Findings {
			if f.Kind == "shape" {
				out[f.Rule+" "+f.Message] = f.Tags
			}
		}
	}
	return out
}

func TestShapeFindingsCarryTags(t *testing.T) {
	srv := pageServer(t, imagePage)
	spec := shapeSpec(t, taggedShape, "")
	res, err := check.Pages(context.Background(), spec, []string{srv.URL + "/"}, check.Options{})
	require.NoError(t, err)
	var found []check.Finding
	for _, f := range res.Pages[0].Findings {
		found = append(found, f)
	}
	require.Len(t, found, 2)
	assert.Equal(t, []string{"Req-62.1"}, found[0].Tags)
	assert.Equal(t, []string{"Req-65.1", "req-10"}, found[1].Tags)
	assert.Equal(t, []string{"Req-62.1", "Req-65.1", "req-10"}, spec.Tags())
}

func TestSelectKeepsTaggedShapes(t *testing.T) {
	srv := pageServer(t, imagePage)
	spec := shapeSpec(t, taggedShape, "")
	run := func(tags, skip []string) *check.Result {
		sel, err := spec.Select(tags, skip)
		require.NoError(t, err)
		res, err := check.Pages(context.Background(), sel, []string{srv.URL + "/"}, check.Options{})
		require.NoError(t, err)
		return res
	}

	only := run([]string{"Req-62.1"}, nil)
	require.Len(t, only.Pages[0].Findings, 1)
	assert.Equal(t, []string{"Req-62.1"}, only.Pages[0].Findings[0].Tags)
	assert.Nil(t, only.Pages[0].Score, "a tag-filtered run has no score")

	skipped := run(nil, []string{"Req-62.1"})
	require.Len(t, skipped.Pages[0].Findings, 1)
	assert.Equal(t, []string{"Req-65.1", "req-10"}, skipped.Pages[0].Findings[0].Tags)

	assert.Len(t, run(nil, nil).Pages[0].Findings, 2, "without a selection the shapes behave as before")
	assert.NotNil(t, run(nil, nil).Pages[0].Score)
}

func TestSelectWithTagsOnlyShapesHaveRunsNoChecks(t *testing.T) {
	srv := pageServer(t, imagePage)
	spec := shapeSpec(t, taggedShape, "rules:\n  - {id: hsts, tags: [security], type: header, name: Strict-Transport-Security, count: 1}\n")
	sel, err := spec.Select([]string{"Req-62.1"}, nil)
	require.NoError(t, err)
	res, err := check.Pages(context.Background(), sel, []string{srv.URL + "/"}, check.Options{})
	require.NoError(t, err)
	require.Len(t, res.Pages[0].Findings, 1)
	assert.Equal(t, "shape", res.Pages[0].Findings[0].Kind)
	assert.Empty(t, res.Pages[0].Passed)
}

func TestSelectTagOfNeitherIsAnError(t *testing.T) {
	spec := shapeSpec(t, taggedShape, "rules:\n  - {id: hsts, tags: [security], type: header, name: Strict-Transport-Security, count: 1}\n")
	_, err := spec.Select([]string{"nope"}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `no rule has the tag "nope", the tags are: Req-62.1, Req-65.1, req-10, security`)
}

const imageSpecChecks = `
decisions:
  image-negotiation: false
rules:
  - id: image-format-avif
    tags: [req-10, Req-65.1]
    type: subresource
    select: ["img[src]"]
    request: {headers: {Accept: "image/avif,*/*;q=0.8"}}
    check: header
    name: Content-Type
    value: {regex: '^image/avif(;|$)'}
  - id: image-vary-accept
    tags: [req-10, Req-65.1]
    type: subresource
    select: ["img[src]"]
    request: {headers: {Accept: "image/avif,image/webp,*/*"}}
    check: header
    name: Vary
    value: {regex: '(?i)(^|,\s*)(accept|\*)\s*(,|$)'}
    enabled-if: image-negotiation
  - id: image-status
    tags: [req-10, Req-64.7]
    type: subresource
    select: ["img[src]"]
    check: status
    expect: ["200"]
  - id: hsts
    tags: [security]
    type: header
    name: Strict-Transport-Security
    count: 1
`

func TestSubresourceRulesThroughThePublicAPI(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/p/1", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body><img src="/image/ok"><img src="/image/gone"></body></html>`))
	})
	mux.HandleFunc("/image/gone", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.HandleFunc("/image/ok", func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Content-Type", "image/jpeg") })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	spec := shapeSpec(t, "<html><body></body></html>", imageSpecChecks)
	sel, err := spec.Select([]string{"Req-65.1"}, nil)
	require.NoError(t, err)
	res, err := check.Pages(context.Background(), sel, []string{srv.URL + "/p/1"}, check.Options{})
	require.NoError(t, err)

	page := res.Pages[0]
	var rules []string
	for _, f := range page.Findings {
		rules = append(rules, f.Rule)
		assert.Equal(t, srv.URL+"/p/1", f.Source)
		assert.Contains(t, f.URL, "/image/")
	}
	assert.Equal(t, []string{"image-format-avif", "image-format-avif"}, rules, "--tag Req-65.1 runs the format rules, Vary is off, no others")
	assert.Empty(t, page.Passed)

	all, err := check.Pages(context.Background(), spec, []string{srv.URL + "/p/1"}, check.Options{})
	require.NoError(t, err)
	var status []check.Finding
	for _, f := range all.Pages[0].Findings {
		if f.Rule == "image-status" {
			status = append(status, f)
		}
	}
	require.Len(t, status, 1)
	assert.Equal(t, srv.URL+"/image/gone", status[0].URL)
	assert.Contains(t, status[0].Message, "status 404, want 200")
}

func TestCrawlFetchesSubresourcesOnce(t *testing.T) {
	var hits atomic.Int32
	mux := http.NewServeMux()
	page := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html><body>" + body + "</body></html>"))
		}
	}
	mux.HandleFunc("/", page(`<a href="/p/2">p2</a><img src="/image/a">`))
	mux.HandleFunc("/p/2", page(`<img src="/image/a">`))
	mux.HandleFunc("/image/a", func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.NotFound(w, r)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	spec := shapeSpec(t, "<html><body></body></html>", imageSpecChecks)
	spec, err := spec.Select([]string{"Req-64.7"}, nil)
	require.NoError(t, err)
	res, err := check.Crawl(context.Background(), spec, check.Site{BaseURL: srv.URL, IgnoreRobots: true}, check.Options{Concurrency: 1})
	require.NoError(t, err)
	assert.EqualValues(t, 1, hits.Load())
	var findings []check.Finding
	for _, p := range res.Pages {
		findings = append(findings, p.Findings...)
	}
	require.Len(t, findings, 1)
	assert.Equal(t, "image-status", findings[0].Rule)
	assert.Equal(t, srv.URL+"/image/a", findings[0].URL)
	assert.Equal(t, srv.URL+"/", findings[0].Source)
}

func TestPagesGroupsAreKeyedByTheTargetAsPassed(t *testing.T) {
	srv := pageServer(t, `<html><body><h1>x</h1></body></html>`)
	dir := t.TempDir()
	for name, body := range map[string]string{
		"groups/pdp.semanticshape.html": `<html><body><h1/></body></html>`,
		"default.semanticshape.html":    `<html><body><h2/></body></html>`,
	} {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, "shapes", name)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shapes", name), []byte(body), 0o644))
	}
	spec, err := check.Load(dir)
	require.NoError(t, err)

	res, err := check.Pages(context.Background(), spec, []string{"/p/1", "/c/1"},
		check.Options{BaseURL: srv.URL, Groups: map[string]string{"/p/1": "pdp"}})
	require.NoError(t, err)
	assert.Equal(t, "pdp", res.Pages[0].Group)
	assert.Empty(t, res.Pages[0].Findings)
	assert.Equal(t, "default", res.Pages[1].Group)
	assert.NotEmpty(t, res.Pages[1].Findings)

	full := srv.URL + "/p/1"
	res, err = check.Pages(context.Background(), spec, []string{full}, check.Options{Groups: map[string]string{full: "pdp"}})
	require.NoError(t, err)
	assert.Equal(t, "pdp", res.Pages[0].Group)
}

func TestOptionsHeadersReachPagesProbesAndSubresources(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]string{}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.URL.Path] = r.Header.Get("Authorization") + "|" + r.Header.Get("Cookie") + "|" + r.Header.Get("Accept")
		mu.Unlock()
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body><img src="/image/a"></body></html>`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	spec := shapeSpec(t, "<html><body></body></html>", `
probes: ["/probe"]
rules:
  - {id: avif, type: subresource, select: ["img[src]"], request: {headers: {Accept: "image/avif"}}, check: status, expect: ["200"]}
`)
	headers := http.Header{"Authorization": {"Bearer t"}, "Cookie": {"a=b"}, "Accept": {"text/html"}}
	_, err := check.Pages(context.Background(), spec, []string{"/"}, check.Options{BaseURL: srv.URL, Headers: headers})
	require.NoError(t, err)
	assert.Equal(t, "Bearer t|a=b|text/html", seen["/"])
	assert.Equal(t, "Bearer t|a=b|text/html", seen["/probe"])
	assert.Equal(t, "Bearer t|a=b|image/avif", seen["/image/a"], "the Accept of the rule replaces the global one")

	clear(seen)
	_, err = check.Crawl(context.Background(), spec, check.Site{BaseURL: srv.URL, IgnoreRobots: true}, check.Options{Headers: headers, Concurrency: 1})
	require.NoError(t, err)
	assert.Equal(t, "Bearer t|a=b|image/avif", seen["/image/a"])
	assert.Equal(t, "Bearer t|a=b|text/html", seen["/probe"])
}

func TestCrawlComparesPagesAcrossLanguages(t *testing.T) {
	mux := http.NewServeMux()
	page := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html><body>" + body + "</body></html>"))
		}
	}
	mux.HandleFunc("/", page(`<a href="/p/1">de</a><a href="/fr/p/1">fr</a>`))
	mux.HandleFunc("/p/1", page(`<main><img src="/i/a"></main>`))
	mux.HandleFunc("/fr/p/1", page(`<main><img src="/i/b"></main>`))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	spec := shapeSpec(t, "<html><body></body></html>", `
rules:
  - {id: same, tags: [Req-64.8], type: cross-page, group-by: '^(?:/fr)?(/p/\d+)$', select: "main img", attr: src}
`)
	res, err := check.Crawl(context.Background(), spec, check.Site{BaseURL: srv.URL, IgnoreRobots: true}, check.Options{Concurrency: 1})
	require.NoError(t, err)
	var findings []check.Finding
	for _, p := range res.Pages {
		findings = append(findings, p.Findings...)
	}
	require.Len(t, findings, 1)
	assert.Equal(t, srv.URL+"/p/1", findings[0].URL, "/fr/p/1 sorts first and is the reference")
	assert.Contains(t, findings[0].Message, "/p/1")
	assert.Equal(t, 3, res.ExitCode())
}

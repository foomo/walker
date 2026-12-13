package ci

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/foomo/walker/go/internal/demoshop"
	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadChecks(t *testing.T, src string) *sitecheck.Rules {
	t.Helper()
	rules, err := sitecheck.Load([]byte(src))
	require.NoError(t, err)
	return rules
}

func writeHTML(t *testing.T, html string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "page.html")
	require.NoError(t, os.WriteFile(file, []byte(html), 0o644))
	return file
}

func ruleIDs(r PageResult) (ids []string) {
	for _, f := range r.Checks {
		ids = append(ids, f.Rule)
	}
	return ids
}

func TestValidatePagesRunsTheChecksNextToTheShapes(t *testing.T) {
	srv := demoServer(t)
	root := loadRoot(t, demoshop.ShapesDir())
	checks := loadChecks(t, `
rules:
  - id: has-group-header
    type: header
    name: `+demoshop.GroupHeader+`
    count: 1
  - id: has-hsts
    tags: [Req-01.1]
    type: header
    name: Strict-Transport-Security
    count: 1
`)
	got := ValidatePages(t.Context(), root, []string{srv.URL + "/"}, ValidateOptions{GroupHeader: demoshop.GroupHeader, Checks: checks})
	require.Len(t, got, 1)
	assert.Equal(t, StateValidated, got[0].State, got[0].Reason)
	assert.NotNil(t, got[0].Report)
	assert.Equal(t, []string{"has-hsts"}, ruleIDs(got[0]))
	assert.Equal(t, []string{"Req-01.1"}, got[0].Checks[0].Tags)
	assert.Equal(t, srv.URL+"/", got[0].Checks[0].URL)
}

func TestValidatePagesWithoutShapesOnlyChecks(t *testing.T) {
	srv := serve(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<html><body><img src="http://img.test/a.jpg"></body></html>`)
	}))
	checks := loadChecks(t, "rules:\n  - id: mixed\n    type: subresource-scheme\n    forbid: http\n")
	got := ValidatePages(t.Context(), nil, []string{srv.URL + "/"}, ValidateOptions{Checks: checks})
	require.Len(t, got, 1)
	assert.Equal(t, StateChecked, got[0].State, got[0].Reason)
	assert.Nil(t, got[0].Report)
	require.Len(t, got[0].Checks, 1)
	assert.Contains(t, got[0].Checks[0].Message, "img src=http://img.test/a.jpg")
	assert.Equal(t, srv.URL+"/", got[0].Checks[0].URL)
}

func TestValidatePagesKeepsTheChecksOfAPageThatDidNotLoad(t *testing.T) {
	srv := demoServer(t)
	checks := loadChecks(t, "rules:\n  - id: ok\n    type: status\n    expect: 200\n")
	got := ValidatePages(t.Context(), nil, []string{srv.URL + "/nope"}, ValidateOptions{Checks: checks})
	assert.Equal(t, StateError, got[0].State)
	assert.Equal(t, 404, got[0].Status)
	require.Len(t, got[0].Checks, 1)
	assert.Contains(t, got[0].Checks[0].Message, "status 404, want 200")
}

func TestValidatePagesFetchesTheProbesOfTheRuleFile(t *testing.T) {
	srv := demoServer(t)
	checks := loadChecks(t, `
probes:
  - `+srv.URL+`/gone
  - `+srv.URL+`/
rules:
  - id: probe-only
    type: header
    name: X-Missing
    count: 1
    when: {kind: probe}
  - id: page-only
    type: header
    name: X-Missing
    count: 1
    when: {kind: page}
`)
	got := ValidatePages(t.Context(), nil, []string{srv.URL + "/"}, ValidateOptions{Checks: checks})
	require.Len(t, got, 2, "the second probe is a target already")
	assert.False(t, got[0].Probe)
	assert.Equal(t, []string{"page-only"}, ruleIDs(got[0]))

	assert.Equal(t, srv.URL+"/gone", got[1].URL)
	assert.True(t, got[1].Probe)
	assert.Equal(t, StateChecked, got[1].State, "a probe may be any status")
	assert.Equal(t, 404, got[1].Status)
	assert.Equal(t, []string{"probe-only"}, ruleIDs(got[1]))
}

func TestValidatePagesProbeThatCannotBeReached(t *testing.T) {
	checks := loadChecks(t, "probes: [\"http://127.0.0.1:1/\"]\nrules:\n  - id: a\n    type: status\n    expect: 200\n")
	got := ValidatePages(t.Context(), nil, nil, ValidateOptions{Checks: checks})
	require.Len(t, got, 1)
	assert.True(t, got[0].Probe)
	assert.Equal(t, StateError, got[0].State)
	assert.NotEmpty(t, got[0].Reason)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestValidatePagesSeesTheRedirectsOfAnInjectedClient(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		resp := &http.Response{Request: req, Header: http.Header{}, Proto: "HTTP/1.1", Body: io.NopCloser(strings.NewReader("<html></html>"))}
		resp.Header.Set("Content-Type", "text/html")
		if req.URL.Scheme == "http" {
			resp.StatusCode = http.StatusFound
			resp.Header.Set("Location", "https://www.shop.test/")
			return resp, nil
		}
		resp.StatusCode = http.StatusOK
		return resp, nil
	})}
	checks := loadChecks(t, "rules:\n  - id: to-https\n    type: redirect\n    from: http\n    to: https\n    hops: 1\n    code: 301\n")
	got := ValidatePages(t.Context(), nil, []string{"http://shop.test/"}, ValidateOptions{Checks: checks, Client: client})
	require.Len(t, got, 1)
	assert.Equal(t, StateChecked, got[0].State, got[0].Reason)
	require.Len(t, got[0].Checks, 1)
	assert.Contains(t, got[0].Checks[0].Message, "first redirect is 302, want 301")
}

func TestValidatePagesChecksSkipFiles(t *testing.T) {
	checks := loadChecks(t, "rules:\n  - id: a\n    type: status\n    expect: 200\n")
	file := writeHTML(t, "<html><body></body></html>")
	got := ValidatePages(t.Context(), nil, []string{file}, ValidateOptions{Checks: checks})
	require.Len(t, got, 1)
	assert.Equal(t, StateChecked, got[0].State, got[0].Reason)
	assert.Empty(t, got[0].Checks, "a file has no response")
}

func TestValidatePagesStopsWithTheContext(t *testing.T) {
	srv := demoServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got := ValidatePages(ctx, nil, []string{srv.URL + "/"}, ValidateOptions{})
	require.Len(t, got, 1)
	assert.Equal(t, StateError, got[0].State)
	assert.Contains(t, got[0].Reason, "context canceled")
}

func TestValidatePagesSaysWhichRulesRan(t *testing.T) {
	srv := demoServer(t)
	checks := loadChecks(t, `
probes: [`+srv.URL+`/gone]
rules:
  - {id: for-pages, type: header, name: X-Missing, count: 1, when: {kind: page}}
  - {id: for-probes, type: header, name: X-Missing, count: 1, when: {kind: probe}}
  - {id: for-both, type: status, expect: [200, 404]}
  - {id: mixed, type: subresource-scheme, forbid: http}
`)
	got := ValidatePages(t.Context(), nil, []string{srv.URL + "/"}, ValidateOptions{Checks: checks})
	require.Len(t, got, 2)
	assert.Equal(t, []string{"for-pages", "for-both", "mixed"}, got[0].Ran)
	assert.Equal(t, []string{"for-probes", "for-both"}, got[1].Ran, "a probe has no html to check")
}

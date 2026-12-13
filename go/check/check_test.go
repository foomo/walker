package check_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/foomo/walker/go/check"
	"github.com/foomo/walker/go/internal/demoshop"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const passingChecks = `
rules:
  - id: group-header
    tags: [Req-9.1]
    type: header
    name: ` + demoshop.GroupHeader + `
    count: 1
`

const failingChecks = `
rules:
  - id: hsts
    tags: [Req-01.1]
    type: header
    name: Strict-Transport-Security
    count: 1
`

// specDir is a spec directory: the demo shop's shapes and the given checks
func specDir(t *testing.T, checks string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.CopyFS(filepath.Join(dir, "shapes"), os.DirFS(demoshop.ShapesDir())))
	if checks != "" {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "checks.yaml"), []byte(checks), 0o644))
	}
	return dir
}

func load(t *testing.T, checks string) *check.Spec {
	t.Helper()
	spec, err := check.Load(specDir(t, checks))
	require.NoError(t, err)
	return spec
}

func demoServer(t *testing.T) *httptest.Server {
	t.Helper()
	handler, err := demoshop.NewHandler(demoshop.EmbeddedFiles(), false)
	require.NoError(t, err)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

func kinds(p check.Page) (shape, checks []check.Finding) {
	for _, f := range p.Findings {
		if f.Kind == "check" {
			checks = append(checks, f)
		} else {
			shape = append(shape, f)
		}
	}
	return shape, checks
}

func TestLoad(t *testing.T) {
	t.Run("shapes and checks", func(t *testing.T) {
		_, err := check.Load(specDir(t, passingChecks))
		assert.NoError(t, err)
	})
	t.Run("only shapes", func(t *testing.T) {
		_, err := check.Load(specDir(t, ""))
		assert.NoError(t, err)
	})
	t.Run("only checks", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "checks.yaml"), []byte(passingChecks), 0o644))
		_, err := check.Load(dir)
		assert.NoError(t, err)
	})
	t.Run("neither", func(t *testing.T) {
		_, err := check.Load(t.TempDir())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "neither")
	})
	t.Run("missing dir", func(t *testing.T) {
		_, err := check.Load(filepath.Join(t.TempDir(), "nope"))
		assert.Error(t, err)
	})
	t.Run("checks lint names file and line", func(t *testing.T) {
		_, err := check.Load(specDir(t, "rules:\n  - id: a\n    type: nope\n"))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "checks.yaml")
		assert.Contains(t, err.Error(), "line 3")
		assert.Contains(t, err.Error(), `unknown type "nope"`)
	})
	t.Run("shape lint", func(t *testing.T) {
		dir := specDir(t, "")
		require.NoError(t, os.WriteFile(filepath.Join(dir, "shapes", "default.semanticshape.html"), []byte("<html><body><h1 score=1/></body></html>"), 0o644))
		_, err := check.Load(dir)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "shapes")
	})
}

func TestPagesRunsShapesAndChecks(t *testing.T) {
	srv := demoServer(t)
	spec := load(t, failingChecks)
	res, err := check.Pages(context.Background(), spec, []string{srv.URL + "/"}, check.Options{GroupHeader: demoshop.GroupHeader})
	require.NoError(t, err)
	require.Len(t, res.Pages, 1)

	page := res.Pages[0]
	assert.Equal(t, srv.URL+"/", page.URL)
	assert.Equal(t, 200, page.Status)
	assert.Equal(t, "index", page.Group)
	assert.Equal(t, check.StateChecked, page.State, page.Reason)
	require.NotNil(t, page.Score, "the shapes scored the page")
	assert.Positive(t, page.Score.Max)

	_, checks := kinds(page)
	require.Len(t, checks, 1)
	assert.Equal(t, "hsts", checks[0].Rule)
	assert.Equal(t, []string{"Req-01.1"}, checks[0].Tags)
	assert.Equal(t, "error", checks[0].Level)
	assert.Contains(t, checks[0].Message, "0 header lines, want 1")
	assert.Equal(t, srv.URL+"/", checks[0].URL)

	assert.True(t, page.Failed)
	assert.True(t, res.Failed())
	assert.Equal(t, 3, res.ExitCode())
	failures := res.Failures()
	require.NotEmpty(t, failures)
	assert.Contains(t, strings.Join(failures, "\n"), srv.URL+"/: hsts: ")
}

func TestPagesCleanRunExitsZero(t *testing.T) {
	srv := demoServer(t)
	res, err := check.Pages(context.Background(), load(t, passingChecks), []string{srv.URL + "/"}, check.Options{GroupHeader: demoshop.GroupHeader})
	require.NoError(t, err)
	assert.False(t, res.Failed(), strings.Join(res.Failures(), "\n"))
	assert.Equal(t, 0, res.ExitCode())
	assert.Equal(t, check.Summary{Pages: 1, Checked: 1}, res.Summary())
	assert.Empty(t, res.Failures())
}

func TestPagesFailOnAndMinScore(t *testing.T) {
	srv := demoServer(t)
	spec := load(t, failingChecks)
	res, err := check.Pages(context.Background(), spec, []string{srv.URL + "/"}, check.Options{GroupHeader: demoshop.GroupHeader, FailOn: "none"})
	require.NoError(t, err)
	assert.Equal(t, 0, res.ExitCode(), "none never breaks on findings")
	assert.NotEmpty(t, res.Pages[0].Findings, "the findings are still reported")

	res, err = check.Pages(context.Background(), load(t, passingChecks), []string{srv.URL + "/"}, check.Options{GroupHeader: demoshop.GroupHeader, MinScore: 100.1})
	require.NoError(t, err)
	assert.Equal(t, 3, res.ExitCode(), "no page scores more than 100 percent")
}

func TestPagesFetchesTheProbesOfTheSpec(t *testing.T) {
	srv := demoServer(t)
	spec := load(t, "probes: ["+srv.URL+"/gone]\n"+passingChecks)
	res, err := check.Pages(context.Background(), spec, []string{srv.URL + "/"}, check.Options{GroupHeader: demoshop.GroupHeader})
	require.NoError(t, err)
	require.Len(t, res.Pages, 2)
	assert.False(t, res.Pages[0].Probe)
	assert.True(t, res.Pages[1].Probe)
	assert.Equal(t, 404, res.Pages[1].Status)
	assert.Equal(t, check.StateChecked, res.Pages[1].State)
	assert.Nil(t, res.Pages[1].Score)
}

func TestPagesUnreachableIsAPageNotAnError(t *testing.T) {
	res, err := check.Pages(context.Background(), load(t, passingChecks), []string{"http://127.0.0.1:1/"}, check.Options{Timeout: 2 * time.Second})
	require.NoError(t, err)
	require.Len(t, res.Pages, 1)
	assert.Equal(t, check.StateError, res.Pages[0].State)
	assert.NotEmpty(t, res.Pages[0].Reason)
	assert.Equal(t, 2, res.ExitCode())
	assert.True(t, res.Failed())
}

func TestPagesSetupErrors(t *testing.T) {
	spec := load(t, passingChecks)
	_, err := check.Pages(context.Background(), nil, []string{"http://x/"}, check.Options{})
	require.Error(t, err)
	_, err = check.Pages(context.Background(), spec, nil, check.Options{})
	require.Error(t, err)
	_, err = check.Pages(context.Background(), spec, []string{"http://x/"}, check.Options{FailOn: "sometimes"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "FailOn")
}

type handlerTransport struct{ http.Handler }

func (h handlerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

func TestPagesWithAnInjectedClientNeedsNoPort(t *testing.T) {
	handler, err := demoshop.NewHandler(demoshop.EmbeddedFiles(), false)
	require.NoError(t, err)
	client := &http.Client{Transport: handlerTransport{handler}}
	res, err := check.Pages(context.Background(), load(t, passingChecks), []string{"http://shop.test/"}, check.Options{Client: client, GroupHeader: demoshop.GroupHeader})
	require.NoError(t, err)
	assert.Equal(t, check.StateChecked, res.Pages[0].State, res.Pages[0].Reason)
	assert.Equal(t, "index", res.Pages[0].Group)
}

func TestPagesStopWithTheContext(t *testing.T) {
	srv := demoServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := check.Pages(ctx, load(t, passingChecks), []string{srv.URL + "/"}, check.Options{})
	require.NoError(t, err)
	assert.Equal(t, check.StateError, res.Pages[0].State)
	assert.Contains(t, res.Pages[0].Reason, "context canceled")
}

func TestWriteFormats(t *testing.T) {
	srv := demoServer(t)
	res, err := check.Pages(context.Background(), load(t, failingChecks), []string{srv.URL + "/"}, check.Options{GroupHeader: demoshop.GroupHeader})
	require.NoError(t, err)

	var text bytes.Buffer
	require.NoError(t, res.Write(&text, "text"))
	assert.Contains(t, text.String(), "❌ hsts [Req-01.1]")

	var js bytes.Buffer
	require.NoError(t, res.Write(&js, "json"))
	assert.True(t, json.Valid(js.Bytes()))

	var junit bytes.Buffer
	require.NoError(t, res.Write(&junit, "junit"))
	assert.Contains(t, junit.String(), "hsts [Req-01.1]")

	var gh bytes.Buffer
	require.NoError(t, res.Write(&gh, "github"))
	assert.Contains(t, gh.String(), "::error title=hsts [Req-01.1]")

	err = res.Write(&bytes.Buffer{}, "xml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "text")
}

func TestCrawl(t *testing.T) {
	srv := demoServer(t)
	res, err := check.Crawl(context.Background(), load(t, failingChecks), check.Site{BaseURL: srv.URL}, check.Options{GroupHeader: demoshop.GroupHeader})
	require.NoError(t, err)
	assert.False(t, res.Truncated)
	require.Greater(t, len(res.Pages), 1)

	groups := map[string]bool{}
	for _, p := range res.Pages {
		assert.NotEqual(t, check.StateError, p.State, "%s: %s", p.URL, p.Reason)
		if p.Score != nil {
			groups[p.Group] = true
		}
	}
	assert.True(t, groups["index"], groups)
	assert.True(t, groups["product"], groups)
	assert.Equal(t, 3, res.ExitCode(), "every page misses the hsts header")
}

func TestCrawlMaxPagesTruncates(t *testing.T) {
	handler, err := demoshop.NewHandler(demoshop.EmbeddedFiles(), false)
	require.NoError(t, err)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(30 * time.Millisecond)
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	res, err := check.Crawl(context.Background(), load(t, passingChecks), check.Site{BaseURL: srv.URL, MaxPages: 2}, check.Options{GroupHeader: demoshop.GroupHeader})
	require.NoError(t, err)
	assert.True(t, res.Truncated)
	assert.Equal(t, 2, res.ExitCode())
}

func TestCrawlFetchesTheProbesToo(t *testing.T) {
	srv := demoServer(t)
	spec := load(t, "probes: ["+srv.URL+"/gone]\n"+passingChecks)
	res, err := check.Crawl(context.Background(), spec, check.Site{BaseURL: srv.URL}, check.Options{GroupHeader: demoshop.GroupHeader})
	require.NoError(t, err)
	var probe *check.Page
	for i, p := range res.Pages {
		if p.URL == srv.URL+"/gone" {
			probe = &res.Pages[i]
		}
	}
	require.NotNil(t, probe)
	assert.True(t, probe.Probe)
	assert.Equal(t, check.StateChecked, probe.State)
}

func TestCrawlSetupErrors(t *testing.T) {
	spec := load(t, passingChecks)
	_, err := check.Crawl(context.Background(), nil, check.Site{BaseURL: "http://x"}, check.Options{})
	require.Error(t, err)
	_, err = check.Crawl(context.Background(), spec, check.Site{}, check.Options{})
	require.Error(t, err)
	_, err = check.Crawl(context.Background(), spec, check.Site{BaseURL: "/relative"}, check.Options{})
	assert.Error(t, err)
}

// A certificate authority and a leaf for www.example.test, for the host checks
func hostServer(t *testing.T, minVersion uint16) (dial func(context.Context, string, string) (net.Conn, error), roots *x509.CertPool) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	caTmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ca"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour * 24 * 365), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	require.NoError(t, err)
	caCert, err := x509.ParseCertificate(caDER)
	require.NoError(t, err)

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	leafTmpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "www.example.test"}, DNSNames: []string{"www.example.test"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour * 24 * 90), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, &leafKey.PublicKey, caKey)
	require.NoError(t, err)

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{leafDER}, PrivateKey: leafKey}},
		MinVersion:   minVersion,
		NextProtos:   []string{"h2", "http/1.1"},
	})
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _ = conn.(*tls.Conn).HandshakeContext(t.Context()); conn.Close() }()
		}
	}()
	roots = x509.NewCertPool()
	roots.AddCert(caCert)
	var d net.Dialer
	return func(ctx context.Context, network, _ string) (net.Conn, error) {
		return d.DialContext(ctx, network, ln.Addr().String())
	}, roots
}

const hostChecks = `
hosts: [www.example.test]
rules:
  - id: tls
    tags: [Req-03.1]
    type: tls
    accept: ["1.2", "1.3"]
    refuse: ["1.0", "1.1"]
  - id: cert
    tags: [Req-03.3]
    type: certificate
    verify: true
    names: [www.example.test]
    min-days: 30
  - id: h2
    tags: [Req-02.2]
    type: proto
    scope: host
    expect: h2
`

func checksOnlySpec(t *testing.T, checks string) *check.Spec {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "checks.yaml"), []byte(checks), 0o644))
	spec, err := check.Load(dir)
	require.NoError(t, err)
	return spec
}

func TestPagesProbesTheHosts(t *testing.T) {
	srv := demoServer(t)
	dial, roots := hostServer(t, tls.VersionTLS12)
	opts := check.Options{Dial: dial, RootCAs: roots}

	res, err := check.Pages(context.Background(), checksOnlySpec(t, hostChecks), []string{srv.URL + "/"}, opts)
	require.NoError(t, err)
	require.Len(t, res.Hosts, 1)
	assert.Equal(t, "www.example.test", res.Hosts[0].Host)
	assert.Empty(t, res.Hosts[0].Findings)
	assert.Equal(t, 0, res.ExitCode(), strings.Join(res.Failures(), "\n"))
	assert.Equal(t, check.Summary{Pages: 1, Checked: 1, Hosts: 1}, res.Summary())

	var text bytes.Buffer
	require.NoError(t, res.Write(&text, "text"))
	assert.Contains(t, text.String(), "host www.example.test")
}

func TestPagesReportsAHostThatBreaksTheRules(t *testing.T) {
	srv := demoServer(t)
	dial, roots := hostServer(t, tls.VersionTLS10) // still speaks TLS 1.0 and 1.1
	res, err := check.Pages(context.Background(), checksOnlySpec(t, hostChecks), []string{srv.URL + "/"}, check.Options{Dial: dial, RootCAs: roots})
	require.NoError(t, err)

	require.Len(t, res.Hosts, 1)
	messages := make([]string, 0, len(res.Hosts[0].Findings))
	for _, f := range res.Hosts[0].Findings {
		assert.Equal(t, "check", f.Kind)
		assert.Equal(t, "tls", f.Rule)
		assert.Equal(t, []string{"Req-03.1"}, f.Tags)
		assert.Equal(t, "www.example.test", f.URL)
		messages = append(messages, f.Message)
	}
	assert.ElementsMatch(t, []string{"TLS 1.0 is accepted, want it refused", "TLS 1.1 is accepted, want it refused"}, messages)
	assert.Equal(t, 3, res.ExitCode())
	assert.Equal(t, 1, res.Summary().HostsFailed)
	assert.Contains(t, strings.Join(res.Failures(), "\n"), "www.example.test: tls: TLS 1.0 is accepted")

	res, err = check.Pages(context.Background(), checksOnlySpec(t, hostChecks), []string{srv.URL + "/"}, check.Options{Dial: dial, RootCAs: roots, FailOn: "none"})
	require.NoError(t, err)
	assert.Equal(t, 0, res.ExitCode())
	assert.Len(t, res.Hosts[0].Findings, 2, "reported all the same")
}

func TestCrawlProbesTheHosts(t *testing.T) {
	srv := demoServer(t)
	dial, roots := hostServer(t, tls.VersionTLS12)
	res, err := check.Crawl(context.Background(), checksOnlySpec(t, hostChecks), check.Site{BaseURL: srv.URL}, check.Options{Dial: dial, RootCAs: roots})
	require.NoError(t, err)
	require.Len(t, res.Hosts, 1)
	assert.Empty(t, res.Hosts[0].Findings)
	assert.Equal(t, 0, res.ExitCode(), strings.Join(res.Failures(), "\n"))
}

func TestPagesSaysWhichChecksPassed(t *testing.T) {
	srv := demoServer(t)
	res, err := check.Pages(context.Background(), checksOnlySpec(t, passingChecks), []string{srv.URL + "/"}, check.Options{})
	require.NoError(t, err)
	assert.Equal(t, []string{"group-header"}, res.Pages[0].Passed)

	res, err = check.Pages(context.Background(), checksOnlySpec(t, failingChecks), []string{srv.URL + "/"}, check.Options{})
	require.NoError(t, err)
	assert.Empty(t, res.Pages[0].Passed, "a check with a finding did not pass")
	assert.NotEmpty(t, res.Pages[0].Findings)
}

func TestPagesCarryTheTagsOfThePassedChecks(t *testing.T) {
	srv := demoServer(t)
	res, err := check.Pages(context.Background(), checksOnlySpec(t, passingChecks), []string{srv.URL + "/"}, check.Options{})
	require.NoError(t, err)
	assert.Equal(t, []check.Check{{ID: "group-header", Tags: []string{"Req-9.1"}}}, res.Pages[0].PassedChecks)
	assert.Equal(t, []string{"group-header"}, res.Pages[0].Passed, "Passed stays the list of ids")

	res, err = check.Pages(context.Background(), checksOnlySpec(t, failingChecks), []string{srv.URL + "/"}, check.Options{})
	require.NoError(t, err)
	assert.Empty(t, res.Pages[0].PassedChecks)
}

func TestHostsCarryTheTagsOfThePassedChecks(t *testing.T) {
	srv := demoServer(t)
	dial, roots := hostServer(t, tls.VersionTLS12)
	res, err := check.Pages(context.Background(), checksOnlySpec(t, hostChecks), []string{srv.URL + "/"}, check.Options{Dial: dial, RootCAs: roots})
	require.NoError(t, err)
	assert.Equal(t, []check.Check{
		{ID: "tls", Tags: []string{"Req-03.1"}},
		{ID: "cert", Tags: []string{"Req-03.3"}},
		{ID: "h2", Tags: []string{"Req-02.2"}},
	}, res.Hosts[0].PassedChecks)
}

func TestHostsSayWhichChecksPassed(t *testing.T) {
	srv := demoServer(t)
	dial, roots := hostServer(t, tls.VersionTLS12)
	res, err := check.Pages(context.Background(), checksOnlySpec(t, hostChecks), []string{srv.URL + "/"}, check.Options{Dial: dial, RootCAs: roots})
	require.NoError(t, err)
	assert.Equal(t, []string{"tls", "cert", "h2"}, res.Hosts[0].Passed)
}

func TestWriteColor(t *testing.T) {
	srv := demoServer(t)
	res, err := check.Pages(context.Background(), checksOnlySpec(t, passingChecks+failingChecks[len("\nrules:\n"):]), []string{srv.URL + "/"}, check.Options{})
	require.NoError(t, err)

	var plain, colored bytes.Buffer
	require.NoError(t, res.Write(&plain, "text"))
	require.NoError(t, res.WriteColor(&colored))
	assert.NotContains(t, plain.String(), "\x1b[")
	assert.Contains(t, plain.String(), "  • ✅ group-header [Req-9.1]")
	assert.Contains(t, colored.String(), "\x1b[32m  • ✅ group-header [Req-9.1]\x1b[0m")
	assert.Contains(t, colored.String(), "\x1b[31m  • ❌ hsts [Req-01.1]")
}

func TestFindingsHaveTheTagsOfTheirRule(t *testing.T) {
	srv := demoServer(t)
	spec := checksOnlySpec(t, "rules:\n  - id: hsts\n    tags: [Req-01.1, security]\n    type: header\n    name: Strict-Transport-Security\n    count: 1\n")
	res, err := check.Pages(context.Background(), spec, []string{srv.URL + "/"}, check.Options{})
	require.NoError(t, err)
	require.Len(t, res.Pages[0].Findings, 1)
	assert.Equal(t, []string{"Req-01.1", "security"}, res.Pages[0].Findings[0].Tags)
}

const taggedChecks = `
rules:
  - {id: hsts, tags: [security], type: header, name: Strict-Transport-Security, count: 1}
  - {id: group-header, tags: [basic], type: header, name: ` + demoshop.GroupHeader + `, count: 1}
`

func TestSelectByTags(t *testing.T) {
	srv := demoServer(t)
	spec := load(t, taggedChecks) // shapes and checks
	opts := check.Options{GroupHeader: demoshop.GroupHeader}
	pages := func(s *check.Spec) *check.Result {
		res, err := check.Pages(context.Background(), s, []string{srv.URL + "/"}, opts)
		require.NoError(t, err)
		return res
	}

	basic, err := spec.Select([]string{"basic"}, nil)
	require.NoError(t, err)
	res := pages(basic)
	assert.Equal(t, 0, res.ExitCode(), strings.Join(res.Failures(), "\n"))
	assert.Equal(t, []string{"group-header"}, res.Pages[0].Passed, "the security check did not run")
	assert.Nil(t, res.Pages[0].Score, "shapes have no tags, a tag selection leaves them out")

	security, err := spec.Select([]string{"security"}, nil)
	require.NoError(t, err)
	assert.Equal(t, 3, pages(security).ExitCode())

	skipped, err := spec.Select(nil, []string{"security"})
	require.NoError(t, err)
	res = pages(skipped)
	assert.Equal(t, 0, res.ExitCode(), strings.Join(res.Failures(), "\n"))
	assert.NotNil(t, res.Pages[0].Score, "skipping a tag keeps the shapes")

	assert.Equal(t, 3, pages(spec).ExitCode(), "the spec itself is not changed by Select")
}

func TestSelectNeedsKnownTags(t *testing.T) {
	spec := load(t, taggedChecks)
	_, err := spec.Select([]string{"securty"}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `no rule has the tag "securty"`)

	assert.Equal(t, []string{"basic", "security"}, spec.Tags())

	shapesOnly, err := check.Load(specDir(t, ""))
	require.NoError(t, err)
	_, err = shapesOnly.Select([]string{"security"}, nil)
	require.Error(t, err, "there are no checks to select from")
	_, err = shapesOnly.Select(nil, []string{"security"})
	require.NoError(t, err)

	var nilSpec *check.Spec
	_, err = nilSpec.Select(nil, nil)
	assert.Error(t, err)
}

func TestPagesBaseURLTakesPathsAndRelativeProbes(t *testing.T) {
	srv := demoServer(t)
	spec := load(t, "probes: [/gone]\n"+passingChecks)
	res, err := check.Pages(context.Background(), spec, []string{"/"}, check.Options{BaseURL: srv.URL, GroupHeader: demoshop.GroupHeader})
	require.NoError(t, err)
	require.Len(t, res.Pages, 2)
	assert.Equal(t, srv.URL+"/", res.Pages[0].URL)
	assert.Equal(t, srv.URL+"/gone", res.Pages[1].URL)
	assert.True(t, res.Pages[1].Probe)
	assert.Equal(t, 404, res.Pages[1].Status)
}

func TestPagesBaseURLSetupErrors(t *testing.T) {
	spec := load(t, passingChecks)
	_, err := check.Pages(context.Background(), spec, []string{"http://other.example.com/"}, check.Options{BaseURL: "http://x"})
	require.Error(t, err)
	_, err = check.Pages(context.Background(), spec, []string{"/"}, check.Options{BaseURL: "/relative"})
	assert.Error(t, err)
}

func TestCrawlFetchesRelativeProbesFromTheBaseURL(t *testing.T) {
	srv := demoServer(t)
	spec := load(t, "probes: [/gone]\n"+passingChecks)
	res, err := check.Crawl(context.Background(), spec, check.Site{BaseURL: srv.URL}, check.Options{GroupHeader: demoshop.GroupHeader})
	require.NoError(t, err)
	var probe *check.Page
	for i, p := range res.Pages {
		if p.URL == srv.URL+"/gone" {
			probe = &res.Pages[i]
		}
	}
	require.NotNil(t, probe)
	assert.True(t, probe.Probe)
	assert.Equal(t, 404, probe.Status)
}

func TestResultsKnowHowLongTheyTook(t *testing.T) {
	srv := demoServer(t)
	spec := load(t, passingChecks)
	res, err := check.Pages(context.Background(), spec, []string{srv.URL + "/"}, check.Options{GroupHeader: demoshop.GroupHeader})
	require.NoError(t, err)
	assert.Positive(t, res.Duration())

	res, err = check.Crawl(context.Background(), spec, check.Site{BaseURL: srv.URL}, check.Options{GroupHeader: demoshop.GroupHeader})
	require.NoError(t, err)
	assert.Positive(t, res.Duration())
	var buf bytes.Buffer
	require.NoError(t, res.Write(&buf, "text"))
	assert.Contains(t, buf.String(), "Time:      ")
}

func TestResultDescribesTheRunWhateverTheCallerDoesWithItsFields(t *testing.T) {
	srv := demoServer(t)
	res, err := check.Pages(context.Background(), load(t, failingChecks), []string{srv.URL + "/"}, check.Options{GroupHeader: demoshop.GroupHeader})
	require.NoError(t, err)
	report := func() string {
		var buf bytes.Buffer
		require.NoError(t, res.Write(&buf, "json"))
		return buf.String()
	}
	code, failures, summary, written := res.ExitCode(), res.Failures(), res.Summary(), report()
	require.Equal(t, 3, code)
	require.NotEmpty(t, failures)

	res.Pages, res.Hosts = nil, nil

	assert.Equal(t, code, res.ExitCode())
	assert.Equal(t, failures, res.Failures(), "the failures are those of the run, like the exit code")
	assert.Equal(t, summary, res.Summary())
	assert.Equal(t, written, report())
}

package lighthouse

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fake struct {
	// fixture is a file of testdata, raw is written instead if set
	fixture, raw string
	exit         int
	stderr       string
	sleep        int
}

type fakeBinary struct {
	path, dir string
}

func (f fakeBinary) args(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, "args.txt"))
	require.NoError(t, err)
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func newFake(t *testing.T, f fake) fakeBinary {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake is a shell script")
	}
	dir := t.TempDir()
	out := f.raw
	if f.fixture != "" {
		data, err := os.ReadFile(filepath.Join("testdata", f.fixture))
		require.NoError(t, err)
		out = string(data)
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "out.json"), []byte(out), 0o644))
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$@\" > %[1]s/args.txt\nprintf '%%s' \"$CHROME_PATH\" > %[1]s/chrome.txt\n", dir)
	if f.sleep > 0 {
		script += fmt.Sprintf("exec sleep %d\n", f.sleep)
	}
	script += fmt.Sprintf("cat %s/out.json\n", dir)
	if f.stderr != "" {
		script += fmt.Sprintf("echo %q >&2\n", f.stderr)
	}
	script += fmt.Sprintf("exit %d\n", f.exit)
	path := filepath.Join(dir, "lighthouse")
	require.NoError(t, os.WriteFile(path, []byte(script), 0o755))
	return fakeBinary{path: path, dir: dir}
}

func TestAuditParses(t *testing.T) {
	bin := newFake(t, fake{fixture: "lhr-good.json"})
	got, err := (&Lighthouse{Path: bin.path}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.NoError(t, err)
	assert.Equal(t, sitecheck.Metrics{
		Version:     "12.3.0",
		LCP:         2100 * time.Millisecond,
		FCP:         1200 * time.Millisecond,
		TBT:         120 * time.Millisecond,
		LongestTask: 212 * time.Millisecond,
		CLS:         0.024,
		Score:       87,
		LCPElement:  &vo.VitalsElement{Tag: "img", Selector: "main > img.hero", Snippet: `<img class="hero" src="/h.jpg">`},
		Shifts: []vo.VitalsElement{
			{Tag: "div", Selector: "#promo-banner", Snippet: `<div id="promo-banner">`, Score: 0.02},
			{Tag: "nav", Selector: "nav.main", Snippet: `<nav class="main">`, Score: 0.004},
		},
		Requests: []sitecheck.NetworkRequest{
			{URL: "https://www.example.com/", Status: 200, Cache: "none"},
			{URL: "https://www.example.com/hero.jpg", Status: 200, Cache: "none", Preload: true},
			{URL: "https://www.example.com/font.woff2", Status: 200, Cache: "none", Preload: true},
			{URL: "https://www.example.com/font.woff2", Status: 200, Cache: "none"},
			{URL: "https://www.example.com/app.js", Status: 200, Cache: "memory"},
			{URL: "https://tag.partner.net/gtm.js", Status: 200, Cache: "none"},
		},
	}, got)
}

func TestAuditNetworkLogIsMissingWithoutItsAudit(t *testing.T) {
	bin := newFake(t, fake{raw: `{"lighthouseVersion":"13.7.0","audits":{}}`})
	got, err := (&Lighthouse{Path: bin.path}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.NoError(t, err)
	assert.Contains(t, got.Missing, "network-requests")
	assert.Empty(t, got.Requests)
}

func TestAuditMissingAudits(t *testing.T) {
	bin := newFake(t, fake{fixture: "lhr-no-longtasks.json"})
	got, err := (&Lighthouse{Path: bin.path}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.NoError(t, err)
	assert.Equal(t, []string{"long-tasks"}, got.Missing)
	assert.Zero(t, got.LongestTask)
	assert.Nil(t, got.LCPElement, "an audit without an element is no element, and not a missing audit")
	assert.Empty(t, got.Shifts)

	empty := newFake(t, fake{raw: `{"lighthouseVersion":"12.3.0","categories":{"performance":{"score":0.5}},"audits":{"long-tasks":{"details":{"items":[]}}}}`})
	got, err = (&Lighthouse{Path: empty.path}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.NoError(t, err)
	assert.NotContains(t, got.Missing, "long-tasks", "present without items is no task")
	assert.Contains(t, got.Missing, "largest-contentful-paint", "an audit without a value is missing")
	assert.Equal(t, float64(50), got.Score)

	noScore := newFake(t, fake{raw: `{"lighthouseVersion":"12.3.0","audits":{}}`})
	got, err = (&Lighthouse{Path: noScore.path}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.NoError(t, err)
	assert.Contains(t, got.Missing, "categories.performance")
}

func TestAuditRuntimeError(t *testing.T) {
	bin := newFake(t, fake{fixture: "lhr-runtime-error.json", exit: 1, stderr: "some node noise"})
	_, err := (&Lighthouse{Path: bin.path}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "NO_FCP")
	assert.NotContains(t, err.Error(), "exit status")

	ok := newFake(t, fake{fixture: "lhr-runtime-error.json"})
	_, err = (&Lighthouse{Path: ok.path}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.Error(t, err, "a runtimeError of an exit 0 run is an error as well")
	assert.Contains(t, err.Error(), "NO_FCP")
}

func TestAuditFailures(t *testing.T) {
	failing := newFake(t, fake{raw: "garbage", exit: 1, stderr: "node: out of memory"})
	_, err := (&Lighthouse{Path: failing.path}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "node: out of memory")

	garbage := newFake(t, fake{raw: "garbage"})
	_, err = (&Lighthouse{Path: garbage.path}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "parse")

	slow := newFake(t, fake{sleep: 5})
	start := time.Now()
	_, err = (&Lighthouse{Path: slow.path, Timeout: 100 * time.Millisecond}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.Error(t, err)
	assert.Equal(t, "lighthouse http://t/: timed out after 100ms", err.Error())
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 3*time.Second)

	_, err = (&Lighthouse{Path: filepath.Join(t.TempDir(), "missing")}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.Error(t, err)
}

func TestAuditCancel(t *testing.T) {
	slow := newFake(t, fake{sleep: 5})
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	start := time.Now()
	_, err := (&Lighthouse{Path: slow.path}).Audit(ctx, "http://t/", sitecheck.AuditOptions{})
	require.ErrorIs(t, err, context.Canceled)
	assert.Less(t, time.Since(start), 3*time.Second)
}

func TestArguments(t *testing.T) {
	l := &Lighthouse{Insecure: true, Args: []string{"--throttling-method=devtools"}}
	assert.Equal(t, []string{
		"http://t/", "--output=json", "--output-path=stdout", "--quiet", "--only-categories=performance",
		"--preset=desktop", "--chrome-flags=--headless=new --ignore-certificate-errors", "--throttling-method=devtools",
	}, l.arguments("http://t/", sitecheck.AuditOptions{FormFactor: "desktop"}))

	for _, a := range l.arguments("http://t/", sitecheck.AuditOptions{FormFactor: "desktop"}) {
		assert.NotContains(t, a, "--form-factor", "Lighthouse rejects a desktop form factor with the mobile screen emulation, the preset sets both")
	}

	plain := (&Lighthouse{ChromeFlags: []string{"--no-sandbox"}}).arguments("http://t/", sitecheck.AuditOptions{})
	assert.Contains(t, plain, "--form-factor=mobile")
	assert.NotContains(t, plain, "--preset=desktop")
	assert.Contains(t, plain, "--chrome-flags=--headless=new --no-sandbox")

	args := (&Lighthouse{Args: []string{"--last"}}).arguments("http://t/", sitecheck.AuditOptions{Header: http.Header{
		"User-Agent": {"UA/1"}, "X-Token": {`a"b`}, "X-Name": {"ünï"},
	}})
	assert.Contains(t, args, "--emulated-user-agent=UA/1")
	assert.Equal(t, "--last", args[len(args)-1])
	var extra string
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, "--extra-headers="); ok {
			extra = v
		}
	}
	var headers map[string]string
	require.NoError(t, json.Unmarshal([]byte(extra), &headers))
	assert.Equal(t, map[string]string{"X-Token": `a"b`, "X-Name": "ünï"}, headers)

	for _, a := range (&Lighthouse{}).arguments("http://t/", sitecheck.AuditOptions{Header: http.Header{"User-Agent": {"UA/1"}}}) {
		assert.False(t, strings.HasPrefix(a, "--extra-headers"), "the user agent alone is no extra header")
	}
	for _, a := range (&Lighthouse{}).arguments("http://t/", sitecheck.AuditOptions{}) {
		assert.False(t, strings.HasPrefix(a, "--extra-headers"))
	}
}

func TestAuditPassesArgumentsAndChrome(t *testing.T) {
	bin := newFake(t, fake{fixture: "lhr-good.json"})
	header := http.Header{"X-Token": {`a"b`}}
	_, err := (&Lighthouse{Path: bin.path, Chrome: "/opt/chrome"}).Audit(context.Background(), "http://t/p?q=1", sitecheck.AuditOptions{Header: header})
	require.NoError(t, err)
	args := bin.args(t)
	assert.Equal(t, "http://t/p?q=1", args[0])
	assert.Contains(t, args, `--extra-headers={"X-Token":"a\"b"}`)
	chrome, err := os.ReadFile(filepath.Join(bin.dir, "chrome.txt"))
	require.NoError(t, err)
	assert.Equal(t, "/opt/chrome", string(chrome))
}

func TestFind(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "lh")
	require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755))
	t.Setenv("PATH", dir)
	t.Setenv("LIGHTHOUSE_BIN", "")

	got, err := Find("lh")
	require.NoError(t, err)
	assert.Equal(t, bin, got)

	t.Setenv("LIGHTHOUSE_BIN", bin)
	for _, name := range []string{"", "auto"} {
		got, err = Find(name)
		require.NoError(t, err)
		assert.Equal(t, bin, got)
	}

	t.Setenv("LIGHTHOUSE_BIN", "")
	_, err = Find("auto")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--lighthouse")
	assert.Contains(t, err.Error(), "$LIGHTHOUSE_BIN")

	l, err := New("lh")
	require.NoError(t, err)
	assert.Equal(t, bin, l.Path)
}

func TestCancelAsksLighthouseToInterrupt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	dir := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\ntrap 'touch %[1]s/int; exit 130' INT\ntrap 'touch %[1]s/term; exit 143' TERM\nsleep 3 >/dev/null 2>&1 &\nwait $!\n", dir)
	path := filepath.Join(dir, "lighthouse")
	require.NoError(t, os.WriteFile(path, []byte(script), 0o755))
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	_, err := (&Lighthouse{Path: path}).Audit(ctx, "http://t/", sitecheck.AuditOptions{})
	require.ErrorIs(t, err, context.Canceled)
	_, interrupted := os.Stat(filepath.Join(dir, "int"))
	_, terminated := os.Stat(filepath.Join(dir, "term"))
	require.NoError(t, interrupted, "chrome-launcher closes Chrome on SIGINT only")
	assert.Error(t, terminated)
}

func TestAuditedButErroredAuditsAreMissing(t *testing.T) {
	audits := map[string]string{
		"errored long-tasks":       `"long-tasks":{"scoreDisplayMode":"error","errorMessage":"trace failed"}`,
		"errored layout-shifts":    `"layout-shifts":{"scoreDisplayMode":"error","errorMessage":"trace failed"}`,
		"errored lcp element":      `"largest-contentful-paint-element":{"scoreDisplayMode":"error","errorMessage":"no lcp"}`,
		"long-tasks without items": `"long-tasks":{}`,
	}
	id := map[string]string{
		"errored long-tasks": "long-tasks", "errored layout-shifts": "layout-shifts",
		"errored lcp element": "largest-contentful-paint-element", "long-tasks without items": "long-tasks",
	}
	for name, audit := range audits {
		t.Run(name, func(t *testing.T) {
			bin := newFake(t, fake{raw: `{"lighthouseVersion":"12.3.0","audits":{` + audit + `}}`})
			got, err := (&Lighthouse{Path: bin.path}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
			require.NoError(t, err)
			assert.Contains(t, got.Missing, id[name])
		})
	}

	notApplicable := newFake(t, fake{raw: `{"lighthouseVersion":"12.3.0","audits":{"long-tasks":{"scoreDisplayMode":"notApplicable"}}}`})
	got, err := (&Lighthouse{Path: notApplicable.path}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.NoError(t, err)
	assert.NotContains(t, got.Missing, "long-tasks", "a page without long tasks is the good case")
	assert.Zero(t, got.LongestTask)
}

func TestAuditReadsTheLCPElementOfLighthouse13(t *testing.T) {
	bin := newFake(t, fake{fixture: "lhr-13.json"})
	got, err := (&Lighthouse{Path: bin.path}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.NoError(t, err)
	assert.Equal(t, "13.7.0", got.Version)
	assert.Empty(t, got.Missing, "Lighthouse 13 has no largest-contentful-paint-element, the insight replaces it")
	assert.Equal(t, &vo.VitalsElement{Tag: "img", Selector: "main > img.hero", Snippet: `<img class="hero" src="/h.jpg">`}, got.LCPElement)
}

func TestAuditLighthouse13WithoutAnLCPNode(t *testing.T) {
	bin := newFake(t, fake{fixture: "lhr-13-no-node.json"})
	got, err := (&Lighthouse{Path: bin.path}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.NoError(t, err)
	assert.Nil(t, got.LCPElement, "the insight ran and named no element")
	assert.NotContains(t, got.Missing, "largest-contentful-paint-element")

	notApplicable := newFake(t, fake{raw: `{"lighthouseVersion":"13.7.0","audits":{"lcp-breakdown-insight":{"scoreDisplayMode":"notApplicable","score":null}}}`})
	got, err = (&Lighthouse{Path: notApplicable.path}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.NoError(t, err)
	assert.Nil(t, got.LCPElement)
	assert.NotContains(t, got.Missing, "largest-contentful-paint-element")
}

func TestAuditLCPElementNeedsOneOfTheAudits(t *testing.T) {
	neither := newFake(t, fake{raw: `{"lighthouseVersion":"13.7.0","audits":{}}`})
	got, err := (&Lighthouse{Path: neither.path}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.NoError(t, err)
	assert.Contains(t, got.Missing, "largest-contentful-paint-element")

	errored := newFake(t, fake{raw: `{"lighthouseVersion":"13.7.0","audits":{"lcp-breakdown-insight":{"errorMessage":"trace failed","score":null}}}`})
	got, err = (&Lighthouse{Path: errored.path}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.NoError(t, err)
	assert.Contains(t, got.Missing, "largest-contentful-paint-element", "an insight that errored measured nothing")

	oldWins := newFake(t, fake{raw: `{"lighthouseVersion":"12.3.0","audits":{
		"largest-contentful-paint-element":{"details":{"type":"list","items":[{"type":"table","items":[{"node":{"selector":"old","snippet":"<h1>"}}]}]}},
		"lcp-breakdown-insight":{"scoreDisplayMode":"informative","details":{"type":"list","items":[{"type":"node","selector":"new","snippet":"<img>"}]}}}}`})
	got, err = (&Lighthouse{Path: oldWins.path}).Audit(context.Background(), "http://t/", sitecheck.AuditOptions{})
	require.NoError(t, err)
	require.NotNil(t, got.LCPElement)
	assert.Equal(t, "old", got.LCPElement.Selector, "the audit of Lighthouse 12 stays the first choice")
}

func TestTailLinesKeepsTheReasonAboveThePointer(t *testing.T) {
	stderr := "\nmise ERROR No version is set for shim: lighthouse\nRun `mise use -g lighthouse@x`\nmise ERROR Run with --verbose\n\n"
	assert.Equal(t, "mise ERROR No version is set for shim: lighthouse | Run `mise use -g lighthouse@x` | mise ERROR Run with --verbose", tailLines(stderr))
	assert.Equal(t, "one", tailLines("one\n"))
	assert.Empty(t, tailLines(""))
}

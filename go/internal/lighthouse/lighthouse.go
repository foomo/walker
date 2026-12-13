// Package lighthouse runs the Lighthouse CLI on a page and reads the Core Web
// Vitals and the audits the web-vitals rules judge from its json report.
package lighthouse

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
)

const (
	defaultTimeout = 3 * time.Minute
	// maxReport is the most json Lighthouse may write: reports are a few MiB
	maxReport = 64 << 20
	// maxLog is what is kept of its stderr, of which only the end is reported
	maxLog = 1 << 20
)

// capture keeps what a process writes up to limit bytes and drops the rest, so
// the process never blocks on a full pipe
type capture struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (c *capture) Write(p []byte) (int, error) {
	if room := c.limit - c.buf.Len(); len(p) > room {
		c.truncated = true
		c.buf.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return c.buf.Write(p)
}

// timeoutError is an audit that ran into the timeout of the runner
type timeoutError struct {
	target  string
	timeout time.Duration
}

func (e timeoutError) Error() string {
	return fmt.Sprintf("lighthouse %s: timed out after %s", e.target, e.timeout)
}

func (e timeoutError) Unwrap() error { return context.DeadlineExceeded }

// Lighthouse audits pages with the Lighthouse CLI, one process per audit.
type Lighthouse struct {
	// Path is the binary
	Path string
	// Chrome is the browser Lighthouse drives, empty leaves it to Lighthouse
	Chrome string
	// ChromeFlags are added to the flags of the Chrome Lighthouse starts, such
	// as --no-sandbox in a container
	ChromeFlags []string
	// Args are more command line flags, appended last
	Args []string
	// Timeout stops an audit that does not finish, 0 is three minutes
	Timeout time.Duration
	// Insecure accepts any certificate
	Insecure bool
}

// Find returns the path of the binary: the one named (a path or a name on
// PATH), else $LIGHTHOUSE_BIN, else lighthouse on PATH. It never falls back to
// npx, which would download code during a run.
func Find(name string) (string, error) {
	if name == "" || name == "auto" {
		name = os.Getenv("LIGHTHOUSE_BIN")
	}
	if name == "" {
		name = "lighthouse"
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("lighthouse %q not found, name one with --lighthouse or $LIGHTHOUSE_BIN: %w", name, err)
	}
	return path, nil
}

// New finds the binary and returns a runner for it.
func New(name string) (*Lighthouse, error) {
	path, err := Find(name)
	if err != nil {
		return nil, err
	}
	return &Lighthouse{Path: path}, nil
}

func (l *Lighthouse) arguments(target string, opts sitecheck.AuditOptions) []string {
	factor := "--form-factor=" + opts.FormFactor
	switch opts.FormFactor {
	case "":
		factor = "--form-factor=mobile"
	case "desktop":
		factor = "--preset=desktop"
	}
	flags := []string{"--headless=new"}
	if l.Insecure {
		flags = append(flags, "--ignore-certificate-errors")
	}
	flags = append(flags, l.ChromeFlags...)
	args := []string{
		target, "--output=json", "--output-path=stdout", "--quiet", "--only-categories=performance",
		factor, "--chrome-flags=" + strings.Join(flags, " "),
	}
	if ua := opts.Header.Get("User-Agent"); ua != "" {
		args = append(args, "--emulated-user-agent="+ua)
	}
	extra := map[string]string{}
	for name, values := range opts.Header {
		if http.CanonicalHeaderKey(name) != "User-Agent" {
			extra[name] = strings.Join(values, ", ")
		}
	}
	if len(extra) > 0 {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(extra)
		args = append(args, "--extra-headers="+strings.TrimSpace(buf.String()))
	}
	return append(args, l.Args...)
}

// Audit runs Lighthouse on the page and returns what it measured. A run that
// Lighthouse itself reports as failed (NO_FCP, a page that does not load) is an
// error naming its code.
func (l *Lighthouse) Audit(ctx context.Context, target string, opts sitecheck.AuditOptions) (sitecheck.Metrics, error) {
	timeout := l.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	stdout, stderr := &capture{limit: maxReport}, &capture{limit: maxLog}
	cmd := exec.CommandContext(runCtx, l.Path, l.arguments(target, opts)...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.Cancel = func() error { return terminate(cmd.Process) }
	cmd.WaitDelay = 5 * time.Second
	if l.Chrome != "" {
		cmd.Env = append(os.Environ(), "CHROME_PATH="+l.Chrome)
	}

	if err := cmd.Run(); err != nil {
		switch {
		case ctx.Err() != nil:
			return sitecheck.Metrics{}, fmt.Errorf("lighthouse %s: %w", target, ctx.Err())
		case runCtx.Err() != nil:
			return sitecheck.Metrics{}, timeoutError{target: target, timeout: timeout}
		}
		if rep, errParse := parse(stdout.buf.Bytes()); errParse == nil && rep.runtimeError() != nil {
			return sitecheck.Metrics{}, fmt.Errorf("lighthouse %s: %w", target, rep.runtimeError())
		}
		return sitecheck.Metrics{}, fmt.Errorf("lighthouse %s: %w: %s", target, err, tailLines(stderr.buf.String()))
	}
	if stdout.truncated {
		return sitecheck.Metrics{}, fmt.Errorf("lighthouse %s: the report is larger than %d MiB", target, maxReport>>20)
	}
	rep, err := parse(stdout.buf.Bytes())
	if err != nil {
		return sitecheck.Metrics{}, fmt.Errorf("lighthouse %s: parse report: %w", target, err)
	}
	if err := rep.runtimeError(); err != nil {
		return sitecheck.Metrics{}, fmt.Errorf("lighthouse %s: %w", target, err)
	}
	return rep.metrics(), nil
}

// tailLines is the end of what a process wrote to stderr: its last lines say
// why it failed, the very last one is often only a pointer to a verbose flag
func tailLines(s string) string {
	var lines []string
	for line := range strings.SplitSeq(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines[max(0, len(lines)-3):], " | ")
}

type report struct {
	Version      string `json:"lighthouseVersion"`
	RuntimeError *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"runtimeError"`
	Categories map[string]struct {
		Score *float64 `json:"score"`
	} `json:"categories"`
	Audits map[string]audit `json:"audits"`
}

type audit struct {
	NumericValue     *float64       `json:"numericValue"`
	ScoreDisplayMode string         `json:"scoreDisplayMode"`
	ErrorMessage     string         `json:"errorMessage"`
	Details          map[string]any `json:"details"`
}

// unusable is an audit Lighthouse did not manage to run: an error, or no
// details at all. Without details it is only measured if it says it does not
// apply, which a page without long tasks does.
func (a audit) unusable() bool {
	return a.ScoreDisplayMode == "error" || a.ErrorMessage != "" || (a.Details == nil && a.ScoreDisplayMode != "notApplicable")
}

func parse(data []byte) (*report, error) {
	var rep report
	if err := json.Unmarshal(data, &rep); err != nil {
		return nil, err
	}
	return &rep, nil
}

func (r *report) runtimeError() error {
	if r.RuntimeError == nil || r.RuntimeError.Code == "" || r.RuntimeError.Code == "NO_ERROR" {
		return nil
	}
	return errors.New(r.RuntimeError.Code + ": " + r.RuntimeError.Message)
}

func (r *report) metrics() sitecheck.Metrics {
	m := sitecheck.Metrics{Version: r.Version}
	missing := func(id string) { m.Missing = append(m.Missing, id) }
	millis := func(id string) time.Duration {
		a, ok := r.Audits[id]
		if !ok || a.NumericValue == nil {
			missing(id)
			return 0
		}
		return time.Duration(*a.NumericValue * float64(time.Millisecond))
	}
	m.LCP = millis("largest-contentful-paint")
	m.FCP = millis("first-contentful-paint")
	m.TBT = millis("total-blocking-time")
	if a, ok := r.Audits["cumulative-layout-shift"]; ok && a.NumericValue != nil {
		m.CLS = *a.NumericValue
	} else {
		missing("cumulative-layout-shift")
	}
	if c, ok := r.Categories["performance"]; ok && c.Score != nil {
		m.Score = *c.Score * 100
	} else {
		missing("categories.performance")
	}

	// Lighthouse 13 dropped largest-contentful-paint-element, its insight
	// carries the element; the audit of 12 stays the first choice
	measured := false
	for _, id := range []string{"largest-contentful-paint-element", "lcp-breakdown-insight"} {
		a, ok := r.Audits[id]
		if !ok || a.unusable() {
			continue
		}
		measured = true
		if node := firstNode(a.Details["items"]); node != nil {
			el := element(node)
			m.LCPElement = &el
			break
		}
	}
	if !measured {
		missing("largest-contentful-paint-element")
	}
	if a, ok := r.Audits["long-tasks"]; !ok || a.unusable() {
		missing("long-tasks")
	} else {
		for _, item := range items(a.Details) {
			if d, ok := item["duration"].(float64); ok {
				m.LongestTask = max(m.LongestTask, time.Duration(d*float64(time.Millisecond)))
			}
		}
	}
	if a, ok := r.Audits["layout-shifts"]; !ok || a.unusable() {
		missing("layout-shifts")
	} else {
		for _, item := range items(a.Details) {
			node, _ := item["node"].(map[string]any)
			if node == nil {
				continue
			}
			el := element(node)
			el.Score, _ = item["score"].(float64)
			m.Shifts = append(m.Shifts, el)
		}
	}
	if a, ok := r.Audits["network-requests"]; !ok || a.unusable() {
		missing("network-requests")
	} else {
		for _, item := range items(a.Details) {
			m.Requests = append(m.Requests, request(item))
		}
		m.Requests = slices.DeleteFunc(m.Requests, func(req sitecheck.NetworkRequest) bool { return req.URL == "" })
	}
	sort.Strings(m.Missing)
	return m
}

// request reads a row of the network-requests audit. Data urls are no
// request to anywhere.
func request(item map[string]any) sitecheck.NetworkRequest {
	u, _ := item["url"].(string)
	if strings.HasPrefix(u, "data:") || strings.HasPrefix(u, "blob:") {
		return sitecheck.NetworkRequest{}
	}
	status, _ := item["statusCode"].(float64)
	cache, _ := item["cache"].(string)
	preload, _ := item["isLinkPreload"].(bool)
	return sitecheck.NetworkRequest{URL: u, Status: int(status), Cache: cache, Preload: preload}
}

func items(details map[string]any) []map[string]any {
	list, _ := details["items"].([]any)
	var out []map[string]any
	for _, item := range list {
		if obj, ok := item.(map[string]any); ok {
			out = append(out, obj)
		}
	}
	return out
}

// firstNode finds the first element anywhere in the items of an audit: its
// nesting differs between Lighthouse versions (a table inside a list, or the
// element itself as an item).
func firstNode(v any) map[string]any {
	switch v := v.(type) {
	case []any:
		for _, item := range v {
			if node := firstNode(item); node != nil {
				return node
			}
		}
	case map[string]any:
		if v["type"] == "node" {
			return v
		}
		if node, ok := v["node"].(map[string]any); ok {
			return node
		}
		if nested, ok := v["items"]; ok {
			return firstNode(nested)
		}
	}
	return nil
}

var tagOf = regexp.MustCompile(`^<\s*([A-Za-z][A-Za-z0-9-]*)`)

func element(node map[string]any) vo.VitalsElement {
	selector, _ := node["selector"].(string)
	snippet, _ := node["snippet"].(string)
	el := vo.VitalsElement{Selector: selector, Snippet: snippet}
	if m := tagOf.FindStringSubmatch(snippet); m != nil {
		el.Tag = strings.ToLower(m[1])
	}
	return el
}

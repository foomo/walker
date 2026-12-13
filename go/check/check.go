// Package check runs a spec against pages: semantic shapes for the structure
// of a page, site checks for headers, redirects, protocol and the urls a page
// references.
//
// A spec is a directory with a shapes/ directory (the shape root) and a
// checks.yaml, either of them optional:
//
//	spec, err := check.Load("spec")
//	res, err := check.Pages(ctx, spec, []string{"https://host/page"}, check.Options{GroupHeader: "x-app"})
//	_ = res.Write(os.Stdout, "text")
//	os.Exit(res.ExitCode())
//
// The package is v0: it can still change. It logs through the default log/slog
// logger and never prints; set slog.SetDefault to silence or redirect it.
package check

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/foomo/walker/go/internal/ci"
	"github.com/foomo/walker/go/internal/config"
	"github.com/foomo/walker/go/internal/render"
	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/foomo/walker/go/internal/sitecheck"
)

// Spec is a loaded spec. It is immutable and safe for concurrent use.
type Spec struct {
	shapes    *semanticshape.Root
	shapesDir string
	checks    *sitecheck.Rules
}

// Load reads the spec in dir: the shape root in dir/shapes and the site checks
// in dir/checks.yaml. At least one has to exist. Problems in either come back
// as one error with file and line.
func Load(dir string) (*Spec, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", dir)
	}
	spec := &Spec{}
	shapesDir := filepath.Join(dir, "shapes")
	if info, err := os.Stat(shapesDir); err == nil && info.IsDir() {
		root, err := semanticshape.LoadRoot(shapesDir)
		if err != nil {
			return nil, fmt.Errorf("shapes: %w", err)
		}
		spec.shapes, spec.shapesDir = root, shapesDir
	}
	checksFile := filepath.Join(dir, "checks.yaml")
	if _, err := os.Stat(checksFile); err == nil {
		rules, err := sitecheck.LoadFile(checksFile)
		if err != nil {
			return nil, err
		}
		spec.checks = rules
	}
	if spec.shapes == nil && spec.checks == nil {
		return nil, fmt.Errorf("%s has neither a shapes directory nor a checks.yaml", dir)
	}
	return spec, nil
}

// Tags lists the tags of the checks and the shapes, sorted.
func (s *Spec) Tags() []string {
	if s == nil {
		return nil
	}
	return ci.Tags(s.shapes, s.checks)
}

// Select returns a spec that runs only some of the checks and shape elements:
// with tags, those that have at least one of them, and without those that have
// any of skipTags, which wins. A selection by tags keeps the shape elements that
// carry a tag, the others report nothing, and the pages get no score. A tag that
// neither a check nor a shape element has is an error - selecting nothing would
// pass for the wrong reason. The spec itself is not changed.
func (s *Spec) Select(tags, skipTags []string) (*Spec, error) {
	if s == nil {
		return nil, errors.New("no spec")
	}
	shapes, checks, err := ci.SelectTags(s.shapes, s.checks, tags, skipTags)
	if err != nil {
		return nil, err
	}
	selected := &Spec{shapes: shapes, checks: checks}
	if shapes != nil {
		selected.shapesDir = s.shapesDir
	}
	return selected, nil
}

// Options are shared by Pages and Crawl. Crawl ignores Group, Groups, BaseURL
// and Insecure, as their comments say.
type Options struct {
	// GroupHeader is the response header that names the shape group of a page
	GroupHeader string
	// Group applies to every target of Pages, instead of the header. Crawl
	// ignores it, a crawled page has the group its header names.
	Group string
	// Groups are the shape groups of single targets of Pages, keyed by the
	// target exactly as passed (a path if BaseURL is set). The group of a target
	// is Groups[target], else Group, else the response header, else "default".
	// Crawl ignores it.
	Groups map[string]string
	// BaseURL is scheme://host, Pages only: the targets are then paths like
	// "/product/1" and the probes of the spec that are paths are joined to it.
	// Crawl ignores it, it takes Site.BaseURL.
	BaseURL string
	// Agent is the user agent, default foomo-walker
	Agent string
	// Headers are sent with every request of Pages, and with the probes and the
	// subresources of Crawl: authentication, cookies. The crawler fetches its own
	// pages without them. A header of a subresource rule replaces the one of
	// the same name here.
	Headers http.Header
	// Concurrency is the number of requests in flight, default 4 for Pages
	// and 2 for Crawl - a crawl can take a site down
	Concurrency int
	// Timeout is per request, default 30s. In Crawl it applies to the probes and
	// the subresources only, not to the pages the crawler fetches.
	Timeout time.Duration
	// Client replaces the http client of Pages: transport, auth, proxy. Crawl
	// uses it for the probes only, the crawler owns its client pool.
	Client *http.Client
	// Insecure turns TLS verification off in Pages. Crawl ignores it, a crawl
	// never verifies.
	Insecure bool
	// RootCAs verify the certificates of the host checks, nil is the system's
	// roots: set it for a staging environment with a private CA
	RootCAs *x509.CertPool
	// Dial replaces how the host checks connect, for a proxy or a test
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// Renderer loads pages in a browser for the rendered rules, see Chrome. Without
	// one those rules fail, they do not pass unchecked.
	Renderer Renderer
	// Auditor runs Lighthouse for the web-vitals rules, see Lighthouse. Without
	// one those rules fail, they do not pass unchecked.
	Auditor Auditor
	// FailOn is the level of findings that fails a page: "error" (default),
	// "warn" or "none"
	FailOn string
	// MinScore fails pages whose shape score is below this percentage, 0 is off
	MinScore float64
}

// Renderer loads a page in a browser, scripts included, and returns its html
// once they ran. Only the user agent of the header is certain to apply.
type Renderer interface {
	Render(ctx context.Context, pageURL string, header http.Header) ([]byte, error)
}

// Chrome returns a Renderer that drives a local Chrome or Chromium, one process
// per page with a fresh profile. name is a path or a name on PATH; empty or
// "auto" looks at $CHROME_BIN and the usual places.
func Chrome(name string) (Renderer, error) {
	c, err := render.New(name)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// ChromeViewport is Chrome with a window of the given size in pixels, for pages
// that build a different navigation for small screens, such as 390 by 844.
func ChromeViewport(name string, width, height int) (Renderer, error) {
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("viewport %dx%d: width and height must be positive", width, height)
	}
	c, err := render.New(name)
	if err != nil {
		return nil, err
	}
	c.Viewport = render.Viewport{Width: width, Height: height}
	return c, nil
}

// Lightpanda returns a Renderer that drives a local Lightpanda: much lighter than
// Chrome, but it implements only part of the web platform and refuses a user
// agent that contains "Mozilla". name is a path or a name on PATH; empty or
// "auto" looks at $LIGHTPANDA_BIN, then PATH.
func Lightpanda(name string) (Renderer, error) {
	l, err := render.NewLightpanda(name)
	if err != nil {
		return nil, err
	}
	return l, nil
}

func (o Options) policy() (ci.Policy, error) {
	failOn := ci.FailOn(o.FailOn)
	if !failOn.Valid() {
		return ci.Policy{}, fmt.Errorf("FailOn is %q, want error, warn or none", o.FailOn)
	}
	return ci.Policy{FailOn: failOn, MinScore: o.MinScore}, nil
}

// Pages checks each target once. A target is an http(s) url or a file (shapes
// only), or a path if Options.BaseURL is set. The probes of the spec are
// fetched after the targets.
//
// The error is for setup problems; a page that does not load is a Page with
// StateError.
func Pages(ctx context.Context, spec *Spec, targets []string, opts Options) (*Result, error) {
	if spec == nil {
		return nil, errors.New("no spec")
	}
	policy, err := opts.policy()
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 && (spec.checks == nil || len(spec.checks.Probes) == 0) {
		return nil, errors.New("no targets")
	}
	groups := opts.Groups
	if opts.BaseURL != "" {
		resolved, err := ci.ResolvePaths(opts.BaseURL, targets)
		if err != nil {
			return nil, err
		}
		groups = make(map[string]string, len(opts.Groups))
		for i, target := range targets {
			if group, ok := opts.Groups[target]; ok {
				groups[resolved[i]] = group
			}
		}
		targets = resolved
	}
	started := time.Now()
	results := ci.ValidatePages(ctx, spec.shapes, targets, ci.ValidateOptions{
		BaseURL:     opts.BaseURL,
		Group:       opts.Group,
		Groups:      groups,
		GroupHeader: opts.GroupHeader,
		Agent:       opts.Agent,
		Headers:     opts.Headers,
		Timeout:     opts.Timeout,
		Insecure:    opts.Insecure,
		Concurrency: opts.Concurrency,
		Checks:      spec.checks,
		Client:      opts.Client,
		Renderer:    opts.Renderer,
		Auditor:     internalOf(opts.Auditor),
	})
	return newResult(spec, policy, results, ci.CheckHosts(ctx, spec.checks, results, opts.hostProber()), false, started), nil
}

func (o Options) hostProber() sitecheck.HostProber {
	return sitecheck.HostProber{RootCAs: o.RootCAs, Dial: o.Dial}
}

// Site is what Crawl walks.
type Site struct {
	// BaseURL is scheme and host, eg https://preview.example.com
	BaseURL string
	// Paths are the start paths, default "/"
	Paths []string
	// Depth limits how deep links are followed, 0 is no limit
	Depth int
	// Ignore are path prefixes that are not followed
	Ignore []string
	// MaxPages stops the crawl soon after this many pages and marks the result
	// Truncated, 0 is no limit. The cap is checked every 100ms, a fast site can
	// overshoot it, or finish before it is noticed.
	MaxPages int
	// IgnoreRobots crawls what robots.txt does not allow
	IgnoreRobots bool
}

// Crawl runs one crawl cycle of a site and checks every response and every html
// page. The probes of the spec are fetched after the crawl. The start paths
// have to load, other pages that do not load are Skipped.
func Crawl(ctx context.Context, spec *Spec, site Site, opts Options) (*Result, error) {
	if spec == nil {
		return nil, errors.New("no spec")
	}
	policy, err := opts.policy()
	if err != nil {
		return nil, err
	}
	base, err := url.Parse(site.BaseURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" || (base.Path != "" && base.Path != "/") {
		return nil, fmt.Errorf("BaseURL %q is not a scheme and host", site.BaseURL)
	}
	paths := site.Paths
	if len(paths) == 0 {
		paths = []string{"/"}
	}
	agent := opts.Agent
	if agent == "" {
		agent = "foomo-walker"
	}
	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = 2
	}
	conf := &config.Config{
		Target:       config.Target{BaseURL: strings.TrimRight(site.BaseURL, "/"), Paths: paths},
		Depth:        site.Depth,
		Ignore:       site.Ignore,
		IgnoreRobots: site.IgnoreRobots,
		GroupHeader:  opts.GroupHeader,
		Agent:        agent,
		Concurrency:  concurrency,
		UseCookies:   true,
	}
	crawlOpts := ci.CrawlOptions{
		MaxPages:  site.MaxPages,
		ShapeRoot: spec.shapes,
		Checks:    spec.checks,
		Probe:     ci.ValidateOptions{Agent: agent, Headers: opts.Headers, Timeout: opts.Timeout, Insecure: true, Concurrency: concurrency, Client: opts.Client, Renderer: opts.Renderer, Auditor: internalOf(opts.Auditor)},
	}
	if site.MaxPages > 0 {
		crawlOpts.PollEvery = 100 * time.Millisecond
	}
	started := time.Now()
	results, truncated, err := ci.Crawl(ctx, conf, crawlOpts)
	if err != nil {
		return nil, err
	}
	return newResult(spec, policy, results, ci.CheckHosts(ctx, spec.checks, results, opts.hostProber()), truncated, started), nil
}

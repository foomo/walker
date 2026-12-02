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

// Tags lists the tags of the checks, sorted.
func (s *Spec) Tags() []string {
	if s == nil || s.checks == nil {
		return nil
	}
	return s.checks.Tags()
}

// Select returns a spec that runs only some of the checks: with tags, the checks
// that have at least one of them, and without the checks that have any of
// skipTags, which wins. Shapes have no tags, so a selection by tags leaves them
// out; skipping tags keeps them. A tag that no check has is an error - selecting
// nothing would pass for the wrong reason. The spec itself is not changed.
func (s *Spec) Select(tags, skipTags []string) (*Spec, error) {
	if s == nil {
		return nil, errors.New("no spec")
	}
	selected := *s
	if len(tags) > 0 {
		selected.shapes, selected.shapesDir = nil, ""
	}
	if s.checks == nil {
		if len(tags) > 0 {
			return nil, errors.New("the spec has no checks to select tags from")
		}
		return &selected, nil
	}
	rules, err := s.checks.Select(tags, skipTags)
	if err != nil {
		return nil, err
	}
	selected.checks = rules
	return &selected, nil
}

// Options are shared by Pages and Crawl.
type Options struct {
	// GroupHeader is the response header that names the shape group of a page
	GroupHeader string
	// Group applies to every target of Pages, instead of the header
	Group string
	// BaseURL is scheme://host, Pages only: the targets are then paths like
	// "/product/1" and the probes of the spec that are paths are joined to it
	BaseURL string
	// Agent is the user agent, default foomo-walker
	Agent string
	// Concurrency is the number of requests in flight, default 4 for Pages
	// and 2 for Crawl - a crawl can take a site down
	Concurrency int
	// Timeout is per request, default 30s; Pages only
	Timeout time.Duration
	// Client replaces the http client of Pages: transport, auth, proxy. Crawl
	// uses it for the probes only, the crawler owns its client pool.
	Client *http.Client
	// Insecure turns TLS verification off in Pages, a crawl never verifies
	Insecure bool
	// RootCAs verify the certificates of the host checks, nil is the system's
	// roots: set it for a staging environment with a private CA
	RootCAs *x509.CertPool
	// Dial replaces how the host checks connect, for a proxy or a test
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// FailOn is the level of findings that fails a page: "error" (default),
	// "warn" or "none"
	FailOn string
	// MinScore fails pages whose shape score is below this percentage, 0 is off
	MinScore float64
}

func (o Options) policy() (ci.Policy, error) {
	switch o.FailOn {
	case "", "error", "warn", "none":
		return ci.Policy{FailOn: o.FailOn, MinScore: o.MinScore}, nil
	}
	return ci.Policy{}, fmt.Errorf("FailOn is %q, want error, warn or none", o.FailOn)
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
	if opts.BaseURL != "" {
		if targets, err = ci.ResolvePaths(opts.BaseURL, targets); err != nil {
			return nil, err
		}
	}
	results := ci.ValidatePages(spec.shapes, targets, ci.ValidateOptions{
		BaseURL:     opts.BaseURL,
		Group:       opts.Group,
		GroupHeader: opts.GroupHeader,
		Agent:       opts.Agent,
		Timeout:     opts.Timeout,
		Insecure:    opts.Insecure,
		Concurrency: opts.Concurrency,
		Checks:      spec.checks,
		Client:      opts.Client,
		Context:     ctx,
	})
	return newResult(spec, policy, results, ci.CheckHosts(ctx, spec.checks, results, opts.hostProber()), false), nil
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
		Probe:     ci.ValidateOptions{Agent: agent, Timeout: opts.Timeout, Insecure: true, Concurrency: concurrency, Client: opts.Client},
	}
	if site.MaxPages > 0 {
		crawlOpts.PollEvery = 100 * time.Millisecond
	}
	results, truncated, err := ci.Crawl(ctx, conf, crawlOpts)
	if err != nil {
		return nil, err
	}
	return newResult(spec, policy, results, ci.CheckHosts(ctx, spec.checks, results, opts.hostProber()), truncated), nil
}

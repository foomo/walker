package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/foomo/walker/go/internal/ci"
	"github.com/foomo/walker/go/internal/config"
	"github.com/foomo/walker/go/internal/sitecheck"
)

func (c *cli) crawl(ctx context.Context, args []string) error {
	var (
		out                   outputFlags
		baseURL               string
		spec                  specFlags
		tags                  tagFlags
		browser               browserFlags
		lighthouse            lighthouseFlags
		groupHeader           string
		concurrency, maxPages int
		fs                    = flag.NewFlagSet("crawl", flag.ContinueOnError)
	)
	fs.SetOutput(c.stderr)
	fs.StringVar(&baseURL, "base-url", "", "replace the base url of the target, for a preview deployment; its paths stay")
	spec.register(fs, "replace the shaperoot of the config")
	tags.register(fs)
	browser.register(fs)
	lighthouse.register(fs)
	fs.StringVar(&groupHeader, "group-header", "", "replace the groupheader of the config")
	fs.IntVar(&concurrency, "concurrency", 0, "replace the concurrency of the config")
	fs.IntVar(&maxPages, "max-pages", 0, "stop after this many pages and fail, 0 is no limit")
	out.register(fs)
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return errFlags
	}
	if len(positional) != 1 {
		return errors.New("expected one config file")
	}
	rep, err := out.resolve()
	if err != nil {
		return err
	}

	if baseURL != "" {
		if err := checkBaseURL(baseURL); err != nil {
			return err
		}
	}
	conf, err := config.Get(positional[0])
	if err != nil {
		return &exitError{code: exitUsage, err: err, msg: "could not load the config", attrs: []any{"config", positional[0]}}
	}
	if baseURL != "" {
		conf.Target.BaseURL = baseURL
	}
	shapeRoot, checksFile, err := spec.resolve()
	if err != nil {
		return err
	}
	if shapeRoot != "" {
		conf.ShapeRoot = shapeRoot
	}
	if checksFile != "" {
		conf.Checks = checksFile
	}
	if groupHeader != "" {
		conf.GroupHeader = groupHeader
	}
	if concurrency > 0 {
		conf.Concurrency = concurrency
	}
	if conf.ShapeRoot == "" && conf.Checks == "" {
		return errors.New("the config has no shaperoot or checks, pass --spec, --shape-root or --checks")
	}
	root, rules, err := loadSpec(conf.ShapeRoot, conf.Checks)
	if err != nil {
		return err
	}
	if root, rules, err = c.selectTags(&tags, root, rules); err != nil {
		return err
	}

	// like the walker, the crawl does not verify TLS, and neither do its probes
	probe := ci.ValidateOptions{Agent: conf.Agent, Insecure: true, Concurrency: conf.Concurrency}
	if probe.Renderer, err = browser.resolve(true); err != nil {
		return err
	}
	if probe.Auditor, err = lighthouse.resolve(&browser, true); err != nil {
		return err
	}
	started := time.Now()
	results, truncated, err := ci.Crawl(ctx, conf, ci.CrawlOptions{MaxPages: maxPages, ShapeRoot: root, Checks: rules, Probe: probe})
	if err != nil {
		return &exitError{code: exitRun, err: err, msg: "could not crawl", attrs: []any{"target", conf.Target.BaseURL}}
	}
	hosts := ci.CheckHosts(ctx, rules, results, sitecheck.HostProber{})
	return c.finish(rep, ci.Run{Results: results, Hosts: hosts, Policy: rep.policy, ShapeRoot: conf.ShapeRoot, Truncated: truncated, Rules: activeRules(rules), Started: started, Duration: time.Since(started)})
}

// checkBaseURL rejects what the crawler would silently drop: it builds its
// urls from scheme and host plus the configured paths
func checkBaseURL(s string) error {
	if ci.CheckBaseURL(s) != nil {
		return fmt.Errorf("--base-url %q must be scheme://host, the paths to crawl come from the config's target paths", s)
	}
	return nil
}

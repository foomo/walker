package main

import (
	"context"
	"flag"
	"fmt"
	"time"

	"github.com/foomo/walker/go/internal/ci"
	"github.com/foomo/walker/go/internal/config"
	"github.com/foomo/walker/go/internal/sitecheck"
)

func (c *cli) crawl(args []string) int {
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
		return 1
	}
	if len(positional) != 1 {
		fmt.Fprintln(c.stderr, "crawl: expected one config file")
		return 1
	}
	policy, formatter, err := out.resolve()
	if err != nil {
		fmt.Fprintln(c.stderr, "crawl:", err)
		return 1
	}

	if baseURL != "" {
		if err := checkBaseURL(baseURL); err != nil {
			fmt.Fprintln(c.stderr, "crawl:", err)
			return 1
		}
	}
	conf, err := config.Get(positional[0])
	if err != nil {
		c.log.Error("could not load the config", "config", positional[0], "error", err)
		return 1
	}
	if baseURL != "" {
		conf.Target.BaseURL = baseURL
	}
	shapeRoot, checksFile, err := spec.resolve()
	if err != nil {
		fmt.Fprintln(c.stderr, "crawl:", err)
		return 1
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
		fmt.Fprintln(c.stderr, "crawl: the config has no shaperoot or checks, pass --spec, --shape-root or --checks")
		return 1
	}
	root, rules, ok := c.loadSpec("crawl", conf.ShapeRoot, conf.Checks)
	if !ok {
		return 1
	}
	if root, rules, ok = c.selectTags("crawl", tags, root, rules); !ok {
		return 1
	}

	// like the walker, the crawl does not verify TLS, and neither do its probes
	probe := ci.ValidateOptions{Agent: conf.Agent, Insecure: true, Concurrency: conf.Concurrency}
	if probe.Renderer, err = browser.resolve(true); err != nil {
		fmt.Fprintln(c.stderr, "crawl:", err)
		return 1
	}
	if probe.Auditor, err = lighthouse.resolve(browser, true); err != nil {
		fmt.Fprintln(c.stderr, "crawl:", err)
		return 1
	}
	started := time.Now()
	results, truncated, err := ci.Crawl(context.Background(), conf, ci.CrawlOptions{MaxPages: maxPages, ShapeRoot: root, Checks: rules, Probe: probe})
	if err != nil {
		c.log.Error("could not crawl", "target", conf.Target.BaseURL, "error", err)
		return 2
	}
	hosts := ci.CheckHosts(context.Background(), rules, results, sitecheck.HostProber{})
	run := ci.Run{Results: results, Hosts: hosts, Policy: policy, ShapeRoot: conf.ShapeRoot, Truncated: truncated, Rules: activeRules(rules), Started: started, Duration: time.Since(started)}
	return c.finish(out, formatter, run)
}

// checkBaseURL rejects what the crawler would silently drop: it builds its
// urls from scheme and host plus the configured paths
func checkBaseURL(s string) error {
	if ci.CheckBaseURL(s) != nil {
		return fmt.Errorf("--base-url %q must be scheme://host, the paths to crawl come from the config's target paths", s)
	}
	return nil
}

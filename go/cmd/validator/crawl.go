package main

import (
	"flag"
	"fmt"
	"net/url"

	"github.com/foomo/walker/go/internal/ci"
	"github.com/foomo/walker/go/internal/config"
	"github.com/foomo/walker/go/internal/semanticshape"
)

func (c *cli) crawl(args []string) int {
	var (
		out                   outputFlags
		baseURL, shapeRoot    string
		groupHeader           string
		concurrency, maxPages int
		fs                    = flag.NewFlagSet("crawl", flag.ContinueOnError)
	)
	fs.SetOutput(c.stderr)
	fs.StringVar(&baseURL, "base-url", "", "replace the base url of the target, for a preview deployment; its paths stay")
	fs.StringVar(&shapeRoot, "shape-root", "", "replace the shaperoot of the config")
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
	if shapeRoot != "" {
		conf.ShapeRoot = shapeRoot
	}
	if groupHeader != "" {
		conf.GroupHeader = groupHeader
	}
	if concurrency > 0 {
		conf.Concurrency = concurrency
	}
	if conf.ShapeRoot == "" {
		fmt.Fprintln(c.stderr, "crawl: the config has no shaperoot, pass --shape-root")
		return 1
	}
	if _, err := semanticshape.LoadRoot(conf.ShapeRoot); err != nil {
		c.log.Error("could not load the shape root", "root", conf.ShapeRoot)
		fmt.Fprintln(c.stderr, err)
		return 1
	}

	results, truncated, err := ci.Crawl(conf, ci.CrawlOptions{MaxPages: maxPages})
	if err != nil {
		c.log.Error("could not crawl", "target", conf.Target.BaseURL, "error", err)
		return 2
	}
	run := ci.Run{Results: results, Policy: policy, ShapeRoot: conf.ShapeRoot, Truncated: truncated}
	return c.finish(out, formatter, run)
}

// checkBaseURL rejects what the crawler would silently drop: it builds its
// urls from scheme and host plus the configured paths
func checkBaseURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("--base-url %q must be scheme://host, the paths to crawl come from the config's target paths", s)
	}
	return nil
}

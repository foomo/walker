package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/foomo/walker/go/internal/ci"
	"github.com/foomo/walker/go/internal/sitecheck"
)

func (c *cli) validate(args []string) int {
	var (
		out         outputFlags
		spec        specFlags
		tags        tagFlags
		browser     browserFlags
		lighthouse  lighthouseFlags
		list        string
		sitemaps    []string
		sample      int
		baseURL     string
		variants    string
		opts        ci.ValidateOptions
		headers     = http.Header{}
		fs          = flag.NewFlagSet("validate", flag.ContinueOnError)
		concurrency int
	)
	fs.SetOutput(c.stderr)
	spec.register(fs, "directory of the semantic shapes")
	tags.register(fs)
	browser.register(fs)
	lighthouse.register(fs)
	fs.StringVar(&list, "list", "", "file with one url or file per line, # starts a comment")
	fs.Func("sitemap", "sitemap or sitemap index whose urls are validated too, repeatable", func(s string) error {
		sitemaps = append(sitemaps, s)
		return nil
	})
	fs.IntVar(&sample, "sitemap-sample", 0, "validate only the first n urls of each sitemap, 0 is all")
	fs.StringVar(&baseURL, "base-url", "", "scheme://host that the targets, which are then paths like /product/1, are joined to")
	fs.StringVar(&variants, "variants", "", "check every spelling of each url too: scheme, case, slash, query (the parameters reversed), query=<name>=<value> (a noise parameter appended, repeatable), host=<name> (repeatable), comma separated; the targets are canonical urls")
	fs.StringVar(&opts.Group, "group", "", "group of every page, default: the group header, then \"default\"")
	fs.StringVar(&opts.GroupHeader, "group-header", "", "response header that names the group of a page")
	fs.StringVar(&opts.Agent, "agent", "foomo-walker", "user agent")
	fs.DurationVar(&opts.Timeout, "timeout", 30*time.Second, "timeout per page")
	fs.BoolVar(&opts.Insecure, "insecure", false, "do not verify TLS certificates")
	fs.IntVar(&concurrency, "concurrency", 4, "pages loaded in parallel")
	fs.Func("header", "request header \"Key: Value\", repeatable; Lighthouse gets it only for web-vitals rules with send-headers: true, and then sends it to every origin the page loads from", func(s string) error {
		k, v, ok := strings.Cut(s, ":")
		if !ok || strings.TrimSpace(k) == "" {
			return errors.New(`expected "Key: Value"`)
		}
		headers.Add(strings.TrimSpace(k), strings.TrimSpace(v))
		return nil
	})
	out.register(fs)
	targets, err := parseInterspersed(fs, args)
	if err != nil {
		return 1
	}
	opts.Headers, opts.Concurrency = headers, concurrency

	shapeRoot, checksFile, err := spec.resolve()
	if err != nil {
		fmt.Fprintln(c.stderr, "validate:", err)
		return 1
	}
	if shapeRoot == "" && checksFile == "" {
		fmt.Fprintln(c.stderr, "validate: nothing to check against, pass --spec, --shape-root or --checks")
		return 1
	}
	policy, formatter, err := out.resolve()
	if err != nil {
		fmt.Fprintln(c.stderr, "validate:", err)
		return 1
	}
	if list != "" {
		listed, err := readList(list)
		if err != nil {
			fmt.Fprintln(c.stderr, "validate:", err)
			return 1
		}
		targets = append(targets, listed...)
	}
	if baseURL != "" {
		if targets, err = ci.ResolvePaths(baseURL, targets); err != nil {
			fmt.Fprintln(c.stderr, "validate:", err)
			return 1
		}
		opts.BaseURL = baseURL
	}
	if len(sitemaps) > 0 {
		listed, err := ci.SitemapTargets(sitemaps, sample, opts)
		if err != nil {
			fmt.Fprintln(c.stderr, "validate:", err)
			return 2
		}
		targets = append(targets, listed...)
	}
	if variants != "" {
		spellings, err := ci.ParseVariants(variants)
		if err == nil {
			targets, err = ci.ExpandVariants(targets, spellings)
		}
		if err != nil {
			fmt.Fprintln(c.stderr, "validate:", err)
			return 1
		}
	}
	root, rules, ok := c.loadSpec("validate", shapeRoot, checksFile)
	if !ok {
		return 1
	}
	if root, rules, ok = c.selectTags("validate", tags, root, rules); !ok {
		return 1
	}
	if len(targets) == 0 && (rules == nil || len(rules.Probes) == 0) {
		fmt.Fprintln(c.stderr, "validate: no pages to validate, pass urls or files, --list or --sitemap")
		return 1
	}
	opts.Checks = rules
	if opts.Renderer, err = browser.resolve(opts.Insecure); err != nil {
		fmt.Fprintln(c.stderr, "validate:", err)
		return 1
	}

	if opts.Auditor, err = lighthouse.resolve(browser, opts.Insecure); err != nil {
		fmt.Fprintln(c.stderr, "validate:", err)
		return 1
	}

	started := time.Now()
	results := ci.ValidatePages(root, targets, opts)
	hosts := ci.CheckHosts(context.Background(), rules, results, sitecheck.HostProber{})
	run := ci.Run{Results: results, Hosts: hosts, Policy: policy, ShapeRoot: shapeRoot, Rules: activeRules(rules), Started: started, Duration: time.Since(started)}
	return c.finish(out, formatter, run)
}

func readList(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var targets []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		targets = append(targets, line)
	}
	return targets, scanner.Err()
}

func activeRules(rules *sitecheck.Rules) []sitecheck.RuleInfo {
	if rules == nil {
		return nil
	}
	return rules.Active()
}

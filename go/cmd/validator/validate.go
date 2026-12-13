package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/foomo/walker/go/internal/ci"
	"github.com/foomo/walker/go/internal/sitecheck"
)

func (c *cli) validate(ctx context.Context, args []string) error {
	var (
		out        outputFlags
		spec       specFlags
		tags       tagFlags
		browser    browserFlags
		lighthouse lighthouseFlags
		list       string
		sitemaps   []string
		sample     int
		baseURL    string
		variants   string
		opts       ci.ValidateOptions
		fs         = flag.NewFlagSet("validate", flag.ContinueOnError)
	)
	opts.Headers = http.Header{}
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
	fs.IntVar(&opts.Concurrency, "concurrency", 4, "pages loaded in parallel")
	fs.Func("header", "request header \"Key: Value\", repeatable; Lighthouse gets it only for web-vitals rules with send-headers: true, and then sends it to every origin the page loads from", func(s string) error {
		k, v, ok := strings.Cut(s, ":")
		if !ok || strings.TrimSpace(k) == "" {
			return errors.New(`expected "Key: Value"`)
		}
		opts.Headers.Add(strings.TrimSpace(k), strings.TrimSpace(v))
		return nil
	})
	out.register(fs)
	targets, err := parseInterspersed(fs, args)
	if err != nil {
		return errFlags
	}

	shapeRoot, checksFile, err := spec.resolve()
	if err != nil {
		return err
	}
	if shapeRoot == "" && checksFile == "" {
		return errors.New("nothing to check against, pass --spec, --shape-root or --checks")
	}
	rep, err := out.resolve()
	if err != nil {
		return err
	}
	if list != "" {
		listed, err := readList(list)
		if err != nil {
			return err
		}
		targets = append(targets, listed...)
	}
	if baseURL != "" {
		if targets, err = ci.ResolvePaths(baseURL, targets); err != nil {
			return err
		}
		opts.BaseURL = baseURL
	}
	if len(sitemaps) > 0 {
		listed, err := ci.SitemapTargets(ctx, sitemaps, sample, opts)
		if err != nil {
			return &exitError{code: exitRun, err: err}
		}
		targets = append(targets, listed...)
	}
	if variants != "" {
		spellings, err := ci.ParseVariants(variants)
		if err != nil {
			return err
		}
		if targets, err = ci.ExpandVariants(targets, spellings); err != nil {
			return err
		}
	}
	root, rules, err := loadSpec(shapeRoot, checksFile)
	if err != nil {
		return err
	}
	if root, rules, err = c.selectTags(&tags, root, rules); err != nil {
		return err
	}
	if len(targets) == 0 && (rules == nil || len(rules.Probes) == 0) {
		return errors.New("no pages to validate, pass urls or files, --list or --sitemap")
	}
	opts.Checks = rules
	if opts.Renderer, err = browser.resolve(opts.Insecure); err != nil {
		return err
	}
	if opts.Auditor, err = lighthouse.resolve(&browser, opts.Insecure); err != nil {
		return err
	}

	started := time.Now()
	results := ci.ValidatePages(ctx, root, targets, opts)
	hosts := ci.CheckHosts(ctx, rules, results, sitecheck.HostProber{})
	return c.finish(rep, ci.Run{Results: results, Hosts: hosts, Policy: rep.policy, ShapeRoot: shapeRoot, Rules: activeRules(rules), Started: started, Duration: time.Since(started)})
}

func readList(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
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

package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/foomo/walker/go/internal/ci"
	"github.com/foomo/walker/go/internal/semanticshape"
)

func (c *cli) validate(args []string) int {
	var (
		out         outputFlags
		shapeRoot   string
		list        string
		opts        ci.ValidateOptions
		headers     = http.Header{}
		fs          = flag.NewFlagSet("validate", flag.ContinueOnError)
		concurrency int
	)
	fs.SetOutput(c.stderr)
	fs.StringVar(&shapeRoot, "shape-root", "", "directory of the semantic shapes (required)")
	fs.StringVar(&list, "list", "", "file with one url or file per line, # starts a comment")
	fs.StringVar(&opts.Group, "group", "", "group of every page, default: the group header, then \"default\"")
	fs.StringVar(&opts.GroupHeader, "group-header", "", "response header that names the group of a page")
	fs.StringVar(&opts.Agent, "agent", "foomo-walker", "user agent")
	fs.DurationVar(&opts.Timeout, "timeout", 30*time.Second, "timeout per page")
	fs.BoolVar(&opts.Insecure, "insecure", false, "do not verify TLS certificates")
	fs.IntVar(&concurrency, "concurrency", 4, "pages loaded in parallel")
	fs.Func("header", "request header \"Key: Value\", repeatable", func(s string) error {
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

	if shapeRoot == "" {
		fmt.Fprintln(c.stderr, "validate: --shape-root is required")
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
	if len(targets) == 0 {
		fmt.Fprintln(c.stderr, "validate: no pages to validate, pass urls or files or --list")
		return 1
	}
	root, err := semanticshape.LoadRoot(shapeRoot)
	if err != nil {
		c.log.Error("could not load the shape root", "root", shapeRoot)
		fmt.Fprintln(c.stderr, err)
		return 1
	}

	run := ci.Run{Results: ci.ValidatePages(root, targets, opts), Policy: policy, ShapeRoot: shapeRoot}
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

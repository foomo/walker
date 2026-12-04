package main

import (
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
)

type cli struct {
	stdout, stderr io.Writer
	log            *slog.Logger
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	c := &cli{stdout: stdout, stderr: stderr, log: slog.New(slog.NewTextHandler(stderr, nil))}
	slog.SetDefault(c.log)
	if len(args) > 0 {
		switch args[0] {
		case "validate":
			return c.validate(args[1:])
		case "crawl":
			return c.crawl(args[1:])
		}
		if len(args) == 3 && !strings.HasPrefix(args[0], "-") {
			return c.legacy(args[0], args[1], args[2])
		}
	}
	c.usage()
	return 1
}

func (c *cli) usage() {
	fmt.Fprint(c.stderr, `foomo walker validator - check pages against semantic shapes and site checks

usage:
  validator validate [flags] <url|file>...
  validator crawl [flags] <config.yaml>
  validator <shape-root> <group> <url|file>

validate and crawl take --spec <dir> (shapes/ is the shape root, checks.yaml the
site checks, both optional), or --shape-root <dir> and --checks <file> one by one
--tag <t> / --skip-tag <t> run only, or leave out, the site checks with that tag
--chrome <path|auto> or --lightpanda <path|auto> lets the rendered rules load pages in a browser

run a subcommand with -help for its flags

exit codes: 0 ok, 1 usage, shape or check file errors, 2 a page could not be
loaded or the crawl could not run, 3 the failure policy is broken
`)
}

// parseInterspersed parses flags that may come before, between or after the
// positional arguments
func parseInterspersed(fs *flag.FlagSet, args []string) (positional []string, err error) {
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return positional, nil
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
}

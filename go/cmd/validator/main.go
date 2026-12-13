package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

const (
	exitUsage  = 1
	exitRun    = 2
	exitPolicy = 3
)

type cli struct {
	stdout, stderr io.Writer
	log            *slog.Logger
}

// exitError is why a command ends with an exit code. A plain error of a command
// is an exitError with exitUsage.
type exitError struct {
	code int
	// err is what went wrong, nil if the report or the flag set has said it
	err error
	// msg and attrs make it a log line with err as its error attribute; detail
	// prints err below the line instead
	msg    string
	attrs  []any
	detail bool
}

func (e *exitError) Error() string {
	switch {
	case e.err == nil:
		return fmt.Sprintf("exit %d", e.code)
	case e.msg != "":
		return e.msg + ": " + e.err.Error()
	}
	return e.err.Error()
}

func (e *exitError) Unwrap() error { return e.err }

// errFlags is a command line the flag set has already complained about
var errFlags = &exitError{code: exitUsage}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	c := &cli{stdout: stdout, stderr: stderr, log: slog.New(slog.NewTextHandler(stderr, nil))}
	slog.SetDefault(c.log)
	command, err := c.dispatch(ctx, args)
	return c.report(command, err)
}

func (c *cli) dispatch(ctx context.Context, args []string) (command string, err error) {
	if len(args) > 0 {
		switch args[0] {
		case "validate":
			return args[0], c.validate(ctx, args[1:])
		case "crawl":
			return args[0], c.crawl(ctx, args[1:])
		}
		if len(args) == 3 && !strings.HasPrefix(args[0], "-") {
			return "", c.legacy(ctx, args[0], args[1], args[2])
		}
	}
	c.usage()
	return "", errFlags
}

// report tells stderr what went wrong in a command and returns the exit code
func (c *cli) report(command string, err error) int {
	if err == nil {
		return 0
	}
	exit, ok := errors.AsType[*exitError](err)
	if !ok {
		exit = &exitError{code: exitUsage, err: err}
	}
	switch {
	case exit.err == nil:
	case exit.msg == "":
		fmt.Fprintf(c.stderr, "%s: %v\n", command, exit.err)
	case exit.detail:
		c.log.Error(exit.msg, exit.attrs...)
		fmt.Fprintln(c.stderr, exit.err)
	default:
		c.log.Error(exit.msg, append(exit.attrs, "error", exit.err)...)
	}
	return exit.code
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
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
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

package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/foomo/walker/go/internal/ci"
)

type outputFlags struct {
	format   string
	output   string
	failOn   string
	minScore float64
	color    string
}

func (o *outputFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&o.format, "format", "text", "report format: "+strings.Join(formatNames(), ", "))
	fs.StringVar(&o.output, "output", "", "write the report to this file instead of stdout")
	fs.StringVar(&o.failOn, "fail-on", "error", "findings that fail a page: error, warn or none")
	fs.StringVar(&o.color, "color", "auto", "color the text report: auto (a terminal), always or never")
	fs.Float64Var(&o.minScore, "min-score", 0, "fail pages that score below this percentage, 0 turns it off")
}

// resolve checks the flags before any page is loaded
func (o outputFlags) resolve() (ci.Policy, ci.Formatter, error) {
	formatter, ok := ci.Formats[o.format]
	if !ok {
		return ci.Policy{}, nil, fmt.Errorf("unknown format %q, use one of: %s", o.format, strings.Join(formatNames(), ", "))
	}
	switch o.failOn {
	case "error", "warn", "none":
	default:
		return ci.Policy{}, nil, fmt.Errorf("unknown --fail-on %q, use error, warn or none", o.failOn)
	}
	if _, err := colorEnabled(o.color, io.Discard, "", os.Getenv, stdoutIsTerminal); err != nil {
		return ci.Policy{}, nil, err
	}
	if o.minScore < 0 || o.minScore > 100 {
		return ci.Policy{}, nil, fmt.Errorf("--min-score %g is not a percentage between 0 and 100", o.minScore)
	}
	return ci.Policy{FailOn: o.failOn, MinScore: o.minScore}, formatter, nil
}

func (o outputFlags) write(formatter ci.Formatter, run ci.Run, stdout io.Writer) error {
	if o.output == "" {
		return formatter(stdout, run)
	}
	f, err := os.Create(o.output)
	if err != nil {
		return err
	}
	if err := formatter(f, run); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func formatNames() []string {
	names := make([]string, 0, len(ci.Formats))
	for name := range ci.Formats {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// finish writes the report, tells stderr why a run failed that no page can be
// blamed for, and returns the exit code
func (c *cli) finish(out outputFlags, formatter ci.Formatter, run ci.Run) int {
	run.Color, _ = colorEnabled(out.color, c.stdout, out.output, os.Getenv, stdoutIsTerminal)
	if err := out.write(formatter, run, c.stdout); err != nil {
		c.log.Error("could not write the report", "error", err)
		return 2
	}
	for _, problem := range run.Problems() {
		c.log.Error(problem)
	}
	return run.ExitCode()
}

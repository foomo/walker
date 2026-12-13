package main

import (
	"flag"
	"fmt"
	"io"
	"os"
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
	fs.StringVar(&o.format, "format", "text", "report format: "+strings.Join(ci.FormatNames(), ", "))
	fs.StringVar(&o.output, "output", "", "write the report to this file instead of stdout")
	fs.StringVar(&o.failOn, "fail-on", "error", "findings that fail a page: error, warn or none")
	fs.StringVar(&o.color, "color", "auto", "color the text report: auto (a terminal), always or never")
	fs.Float64Var(&o.minScore, "min-score", 0, "fail pages that score below this percentage, 0 turns it off")
}

// reporter is what the output flags ask for, once they are checked
type reporter struct {
	policy    ci.Policy
	formatter ci.Formatter
	color     colorMode
	// file is where the report goes instead of stdout, if set
	file string
}

// resolve checks the flags before any page is loaded
func (o *outputFlags) resolve() (reporter, error) {
	formatter, err := ci.FormatterFor(o.format)
	if err != nil {
		return reporter{}, fmt.Errorf("unknown format %q, use one of: %s", o.format, strings.Join(ci.FormatNames(), ", "))
	}
	failOn := ci.FailOn(o.failOn)
	if failOn == "" || !failOn.Valid() {
		return reporter{}, fmt.Errorf("unknown --fail-on %q, use error, warn or none", o.failOn)
	}
	color, err := parseColorMode(o.color)
	if err != nil {
		return reporter{}, err
	}
	if o.minScore < 0 || o.minScore > 100 {
		return reporter{}, fmt.Errorf("--min-score %g is not a percentage between 0 and 100", o.minScore)
	}
	return reporter{policy: ci.Policy{FailOn: failOn, MinScore: o.minScore}, formatter: formatter, color: color, file: o.output}, nil
}

func (r reporter) write(run ci.Run, stdout io.Writer) error {
	if r.file == "" {
		return r.formatter(stdout, run)
	}
	f, err := os.Create(r.file)
	if err != nil {
		return err
	}
	if err := r.formatter(f, run); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// finish writes the report and logs why a run failed that no page can be
// blamed for. A run that is not clean is an error with its exit code.
func (c *cli) finish(r reporter, run ci.Run) error {
	run.Color = r.color.enabled(c.stdout, r.file, os.Getenv, stdoutIsTerminal)
	if err := r.write(run, c.stdout); err != nil {
		return &exitError{code: exitRun, err: err, msg: "could not write the report"}
	}
	for _, problem := range run.Problems() {
		c.log.Error(problem)
	}
	if code := run.ExitCode(); code != 0 {
		return &exitError{code: code}
	}
	return nil
}

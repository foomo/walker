package ci

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

type Formatter func(w io.Writer, run Run) error

// Format is the name of a report format.
type Format string

const (
	TextFormat   Format = "text"
	JSONFormat   Format = "json"
	JUnitFormat  Format = "junit"
	GitHubFormat Format = "github"
)

var formats = map[Format]Formatter{
	TextFormat:   FormatText,
	JSONFormat:   FormatJSON,
	JUnitFormat:  FormatJUnit,
	GitHubFormat: FormatGitHub,
}

// FormatNames are the names of the report formats, sorted.
func FormatNames() []string {
	names := make([]string, 0, len(formats))
	for name := range formats {
		names = append(names, string(name))
	}
	slices.Sort(names)
	return names
}

// FormatterFor returns the formatter of the format with this name.
func FormatterFor(name string) (Formatter, error) {
	formatter, ok := formats[Format(name)]
	if !ok {
		return nil, fmt.Errorf("unknown format %q, want %s", name, strings.Join(FormatNames(), ", "))
	}
	return formatter, nil
}

// errWriter remembers the first write error, so formatters can print line by
// line and report it once
type errWriter struct {
	w   io.Writer
	err error
}

func (e *errWriter) Write(p []byte) (int, error) {
	if e.err != nil {
		return 0, e.err
	}
	n, err := e.w.Write(p)
	e.err = err
	return n, err
}

func (e *errWriter) printf(format string, args ...any) {
	fmt.Fprintf(e, format, args...)
}

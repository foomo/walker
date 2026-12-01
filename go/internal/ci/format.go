package ci

import (
	"fmt"
	"io"
)

type Formatter func(w io.Writer, run Run) error

var Formats = map[string]Formatter{
	"text":   FormatText,
	"json":   FormatJSON,
	"junit":  FormatJUnit,
	"github": FormatGitHub,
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

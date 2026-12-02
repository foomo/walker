package main

import (
	"fmt"
	"io"
	"os"
)

// colorEnabled decides whether the text report is colored. --color always and
// never are taken as they are; auto colors only a terminal that is not asked to
// stay plain (NO_COLOR, TERM=dumb) and not a report written to a file.
func colorEnabled(mode string, stdout io.Writer, output string, getenv func(string) string, isTerminal func(io.Writer) bool) (bool, error) {
	switch mode {
	case "always":
		return true, nil
	case "never":
		return false, nil
	case "auto":
		return output == "" && isTerminal(stdout) && getenv("NO_COLOR") == "" && getenv("TERM") != "dumb", nil
	}
	return false, fmt.Errorf("unknown --color %q, use auto, always or never", mode)
}

// stdoutIsTerminal is true for a character device that is not /dev/null
func stdoutIsTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(info, null)
}

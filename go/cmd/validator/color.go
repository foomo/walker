package main

import (
	"fmt"
	"io"
	"os"
)

type colorMode string

const (
	colorAuto   colorMode = "auto"
	colorAlways colorMode = "always"
	colorNever  colorMode = "never"
)

func parseColorMode(s string) (colorMode, error) {
	switch mode := colorMode(s); mode {
	case colorAuto, colorAlways, colorNever:
		return mode, nil
	}
	return "", fmt.Errorf("unknown --color %q, use auto, always or never", s)
}

// enabled decides whether the text report is colored. Always and never are
// taken as they are; auto colors only a terminal that is not asked to stay
// plain (NO_COLOR, TERM=dumb) and not a report written to the file output.
func (m colorMode) enabled(stdout io.Writer, output string, getenv func(string) string, isTerminal func(io.Writer) bool) bool {
	switch m {
	case colorAlways:
		return true
	case colorNever:
		return false
	}
	return output == "" && isTerminal(stdout) && getenv("NO_COLOR") == "" && getenv("TERM") != "dumb"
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

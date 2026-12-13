package render

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/foomo/walker/go/internal/sitecheck"
)

// The browser logs a console message as
//
//	[pid:tid:0102/030405.678901:INFO:CONSOLE:12] "text", source: https://x/a.js (12)
//
// (older versions write CONSOLE(12)). A message with line breaks goes over
// several lines, the next entry starts with a bracketed prefix again.
var (
	consoleEntry = regexp.MustCompile(`^\[\d+:\d+:\d{4}/\d{6}\.\d+:[A-Z0-9]+:CONSOLE(?:\(\d+\)|:\d+)\] (.*)$`)
	logEntry     = regexp.MustCompile(`^\[\d+:\d+:\d{4}/\d{6}\.\d+:`)
	consoleBody  = regexp.MustCompile(`(?s)^"(.*)", source: (.*) \((\d+)\)$`)
)

func parseConsole(stderr string) []sitecheck.ConsoleMessage {
	var out []sitecheck.ConsoleMessage
	var current strings.Builder
	open := false
	flush := func() {
		if !open {
			return
		}
		body := strings.TrimRight(current.String(), "\n ")
		current.Reset()
		open = false
		if m := consoleBody.FindStringSubmatch(body); m != nil {
			line, _ := strconv.Atoi(m[3])
			out = append(out, sitecheck.ConsoleMessage{Text: m[1], Source: m[2], Line: line})
		}
	}
	for line := range strings.SplitSeq(stderr, "\n") {
		line = strings.TrimRight(line, "\r")
		switch m := consoleEntry.FindStringSubmatch(line); {
		case m != nil:
			flush()
			current.WriteString(m[1])
			open = true
		case logEntry.MatchString(line):
			flush()
		case open:
			current.WriteByte('\n')
			current.WriteString(line)
		}
	}
	flush()
	return out
}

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
	var current []string
	flush := func() {
		if current == nil {
			return
		}
		body := strings.TrimRight(strings.Join(current, "\n"), "\n ")
		current = nil
		if m := consoleBody.FindStringSubmatch(body); m != nil {
			line, _ := strconv.Atoi(m[3])
			out = append(out, sitecheck.ConsoleMessage{Text: m[1], Source: m[2], Line: line})
		}
	}
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimRight(line, "\r")
		switch m := consoleEntry.FindStringSubmatch(line); {
		case m != nil:
			flush()
			current = []string{m[1]}
		case logEntry.MatchString(line):
			flush()
		case current != nil:
			current = append(current, line)
		}
	}
	flush()
	return out
}

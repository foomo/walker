package sitecheck

import (
	"regexp"
	"strconv"

	"github.com/foomo/walker/go/internal/vo"
)

// ConsoleMessage is a line the page wrote to the browser console, a message of
// the browser itself included.
type ConsoleMessage struct {
	Text   string
	Source string
	Line   int
}

// CheckConsole reports the messages the rule's forbid pattern matches, each
// once.
func (t PageTarget) CheckConsole(messages []ConsoleMessage) []vo.CheckFinding {
	var out []vo.CheckFinding
	seen := map[ConsoleMessage]bool{}
	for _, m := range messages {
		if seen[m] || !t.rule.forbidTextRe.MatchString(m.Text) {
			continue
		}
		seen[m] = true
		where := m.Source
		if m.Line > 0 {
			where += ":" + strconv.Itoa(m.Line)
		}
		out = append(out, t.rule.finding(t.URL, "console: %s (%s)", m.Text, where))
	}
	return out
}

func lintConsole(rule *Rule, add func(string, string, ...any)) {
	lintSelection(rule, add)
	rule.forbidTextRe = nil
	if rule.Forbid == "" {
		add("forbid", "forbid is required: a regex for the console messages that fail the rule")
		return
	}
	re, err := regexp.Compile(rule.Forbid)
	if err != nil {
		add("forbid", "regex: %v", err)
		return
	}
	rule.forbidTextRe = re
}

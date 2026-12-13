package sitecheck

import (
	"fmt"
	"path"
	"strings"

	"github.com/andybalholm/cascadia"
)

type linter struct {
	rule *Rule
	errs LintErrors
}

func (l *linter) errorf(line int, format string, args ...any) {
	l.errs = append(l.errs, LintError{Line: line, Message: fmt.Sprintf(format, args...)})
}

func (l *linter) addf(key, format string, args ...any) {
	line := l.rule.keyLines[key]
	if line == 0 {
		line = l.rule.line
	}
	l.errorf(line, format, args...)
}

type keySet struct {
	key string
	set bool
}

func (l *linter) onlyFor(what string, keys ...keySet) {
	for _, k := range keys {
		if k.set {
			l.addf(k.key, "%s is only for %s", k.key, what)
		}
	}
}

func compileSelector(sel string) (cascadia.Selector, bool) {
	if strings.TrimSpace(sel) == "" {
		return nil, false
	}
	compiled, err := cascadia.Compile(sel)
	return compiled, err == nil
}

func (l *linter) selectors(key string, selectors []string) []cascadia.Selector {
	var out []cascadia.Selector
	for _, sel := range selectors {
		compiled, ok := compileSelector(sel)
		if !ok {
			l.addf(key, "invalid selector %q", sel)
			continue
		}
		out = append(out, compiled)
	}
	return out
}

func globOK(pattern string) bool {
	_, err := path.Match(pattern, "")
	return err == nil
}

var anchorSelector = cascadia.MustCompile("a[href]")

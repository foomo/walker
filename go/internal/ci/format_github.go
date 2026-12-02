package ci

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/foomo/walker/go/internal/vo"
)

type annotation struct {
	level   string
	file    string
	line    int
	title   string
	message string
	pages   int
	first   string
	// firstSource is the page that referenced first, for checks of subresources
	firstSource string
	lastPage    string
}

type annotationKey struct {
	level, source, rule, message string
	pageError                    bool
}

// FormatGitHub writes workflow commands. Findings sit on the shape rule they
// come from, not on the page, so the same finding across many pages is one
// annotation: GitHub shows only a few per step.
func FormatGitHub(w io.Writer, run Run) error {
	var (
		annotations []*annotation
		byKey       = map[annotationKey]*annotation{}
	)
	for _, r := range run.Results {
		switch r.State {
		case StateError:
			key := annotationKey{level: "error", message: r.Reason, pageError: true}
			a, ok := byKey[key]
			if !ok {
				a = &annotation{level: "error", message: r.Reason, first: r.URL}
				byKey[key] = a
				annotations = append(annotations, a)
			}
			a.pages++
		case StateValidated:
			if r.Report == nil {
				break
			}
			for _, f := range r.Report.Findings {
				level := annotationLevel(string(f.Severity))
				key := annotationKey{level: level, source: f.Source, rule: label(f.Rule, f.Tags), message: f.Message}
				a, ok := byKey[key]
				if !ok {
					file, line := splitSource(f.Source)
					a = &annotation{level: level, file: annotationFile(run.ShapeRoot, file), line: line, title: key.rule, message: f.Message, first: r.URL}
					byKey[key] = a
					annotations = append(annotations, a)
				}
				if a.lastPage != r.URL {
					a.pages++
					a.lastPage = r.URL
				}
			}
		}
		for _, f := range r.Checks {
			level := checkAnnotationLevel(f.Level)
			key := annotationKey{level: level, rule: ruleLabel(f), message: f.Message}
			a, ok := byKey[key]
			if !ok {
				a = &annotation{level: level, title: key.rule, message: f.Message, first: f.URL, firstSource: f.Source}
				byKey[key] = a
				annotations = append(annotations, a)
			}
			if a.lastPage != r.URL {
				a.pages++
				a.lastPage = r.URL
			}
		}
	}
	for _, h := range run.Hosts {
		for _, f := range h.Checks {
			level := checkAnnotationLevel(f.Level)
			key := annotationKey{level: level, rule: ruleLabel(f), message: f.Message}
			a, ok := byKey[key]
			if !ok {
				a = &annotation{level: level, title: key.rule, message: f.Message, first: f.URL, firstSource: f.Source}
				byKey[key] = a
				annotations = append(annotations, a)
			}
			if a.lastPage != h.Host {
				a.pages++
				a.lastPage = h.Host
			}
		}
	}
	out := &errWriter{w: w}
	for _, problem := range run.Problems() {
		out.printf("::error::%s\n", escapeData(problem))
	}
	for _, a := range annotations {
		out.printf("%s\n", a.command())
	}
	return out.err
}

func (a *annotation) command() string {
	first := a.first
	if a.firstSource != "" {
		first += " on " + a.firstSource
	}
	message := first + ": " + a.message
	if a.pages > 1 {
		message = fmt.Sprintf("%s (%d pages, first: %s)", a.message, a.pages, first)
	}
	var props []string
	if a.file != "" {
		props = append(props, "file="+escapeProperty(a.file))
	}
	if a.line > 0 {
		props = append(props, "line="+strconv.Itoa(a.line))
	}
	if a.title != "" {
		props = append(props, "title="+escapeProperty(a.title))
	}
	head := "::" + a.level
	if len(props) > 0 {
		head += " " + strings.Join(props, ",")
	}
	return head + "::" + escapeData(message)
}

func checkAnnotationLevel(level vo.ValidationLevel) string {
	switch level {
	case vo.ValidationLevelError:
		return "error"
	case vo.ValidationLevelWarning:
		return "warning"
	}
	return "notice"
}

func annotationLevel(severity string) string {
	switch severity {
	case "error":
		return "error"
	case "warn":
		return "warning"
	}
	return "notice"
}

// splitSource splits "<file>:<line>"; a source without a numeric line is
// all file
func splitSource(source string) (file string, line int) {
	i := strings.LastIndex(source, ":")
	if i < 0 {
		return source, 0
	}
	n, err := strconv.Atoi(source[i+1:])
	if err != nil || n <= 0 {
		return source, 0
	}
	return source[:i], n
}

func annotationFile(shapeRoot, file string) string {
	if file == "" {
		return ""
	}
	p := file
	if shapeRoot != "" {
		p = filepath.Join(shapeRoot, file)
	}
	if filepath.IsAbs(p) {
		if wd, err := os.Getwd(); err == nil {
			if rel, err := filepath.Rel(wd, p); err == nil && !strings.HasPrefix(rel, "..") {
				p = rel
			}
		}
	}
	return filepath.ToSlash(p)
}

var (
	dataEscaper     = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A")
	propertyEscaper = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C")
)

func escapeData(s string) string     { return dataEscaper.Replace(s) }
func escapeProperty(s string) string { return propertyEscaper.Replace(s) }

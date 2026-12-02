package sitecheck

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	yaml "gopkg.in/yaml.v3"
)

type Rules struct {
	OwnHosts  []string        `yaml:"ownhosts"`
	Hosts     []string        `yaml:"hosts"`
	Probes    []string        `yaml:"probes"`
	Decisions map[string]bool `yaml:"decisions"`
	List      []Rule          `yaml:"rules"`
}

type Rule struct {
	ID         string      `yaml:"id"`
	Tags       StringList  `yaml:"tags"`
	Type       string      `yaml:"type"`
	Severity   string      `yaml:"severity"`
	Scope      string      `yaml:"scope"`
	When       When        `yaml:"when"`
	EnabledIf  string      `yaml:"enabled-if"`
	DisabledIf string      `yaml:"disabled-if"`
	Name       string      `yaml:"name"`
	Count      *int        `yaml:"count"`
	Value      *ValueMatch `yaml:"value"`
	Contains   string      `yaml:"contains"`
	AbsentText string      `yaml:"absent-text"`
	Expect     StringList  `yaml:"expect"`
	From       string      `yaml:"from"`
	To         string      `yaml:"to"`
	Hops       *int        `yaml:"hops"`
	Code       int         `yaml:"code"`
	Forbid     string      `yaml:"forbid"`
	Ignore     []string    `yaml:"ignore"`
	Accept     []string    `yaml:"accept"`
	Refuse     []string    `yaml:"refuse"`
	Verify     bool        `yaml:"verify"`
	Names      []string    `yaml:"names"`
	MinDays    int         `yaml:"min-days"`

	line     int
	keyLines map[string]int
}

type When struct {
	Hop         string `yaml:"hop"`
	Scheme      string `yaml:"scheme"`
	Status      string `yaml:"status"`
	Host        string `yaml:"host"`
	ContentType string `yaml:"content-type"`
	Kind        string `yaml:"kind"`
}

type ValueMatch struct {
	Regex string `yaml:"regex"`
	Min   *int   `yaml:"min"`

	re *regexp.Regexp
}

// StringList reads a yaml scalar or a sequence of scalars.
type StringList []string

func (s *StringList) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*s = StringList{n.Value}
		return nil
	}
	var list []string
	if err := n.Decode(&list); err != nil {
		return err
	}
	*s = list
	return nil
}

type LintError struct {
	Line    int
	Message string
}

type LintErrors []LintError

func (e LintErrors) Error() string {
	lines := make([]string, len(e))
	for i, le := range e {
		lines[i] = "line " + strconv.Itoa(le.Line) + ": " + le.Message
	}
	return strings.Join(lines, "\n")
}

var ruleTypes = map[string]bool{
	"header": true, "proto": true, "status": true, "redirect": true,
	"subresource-scheme": true, "link-scheme": true, "tls": true, "certificate": true,
}

var yamlLine = regexp.MustCompile(`line (\d+): (.*)`)

// Load parses a rule file. Problems come back as LintErrors, with the line of
// the offending key.
func Load(data []byte) (*Rules, error) {
	r := &Rules{}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(r); err != nil && err.Error() != "EOF" {
		return nil, yamlLintErrors(err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, yamlLintErrors(err)
	}
	attachLines(r, &doc)
	if lint := r.lint(); len(lint) > 0 {
		return nil, lint
	}
	return r, nil
}

// LoadFile reads and loads a rule file.
func LoadFile(file string) (*Rules, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	r, err := Load(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return r, nil
}

func yamlLintErrors(err error) LintErrors {
	var typeErr *yaml.TypeError
	messages := []string{err.Error()}
	if errors.As(err, &typeErr) {
		messages = typeErr.Errors
	}
	var out LintErrors
	for _, m := range messages {
		le := LintError{Message: m}
		if match := yamlLine.FindStringSubmatch(m); match != nil {
			le.Line, _ = strconv.Atoi(match[1])
			le.Message = match[2]
		}
		if strings.HasPrefix(le.Message, "field ref not found") {
			le.Message = "ref is not a key any more, use tags: [..]"
		}
		out = append(out, le)
	}
	return out
}

func attachLines(r *Rules, doc *yaml.Node) {
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return
	}
	top := doc.Content[0]
	for i := 0; i+1 < len(top.Content); i += 2 {
		if top.Content[i].Value != "rules" || top.Content[i+1].Kind != yaml.SequenceNode {
			continue
		}
		for j, item := range top.Content[i+1].Content {
			if j >= len(r.List) {
				break
			}
			r.List[j].line = item.Line
			r.List[j].keyLines = map[string]int{}
			for k := 0; k+1 < len(item.Content); k += 2 {
				r.List[j].keyLines[item.Content[k].Value] = item.Content[k].Line
			}
		}
	}
}

func (r *Rules) lint() LintErrors {
	var out LintErrors
	seen := map[string]bool{}
	for i := range r.List {
		rule := &r.List[i]
		add := func(key, format string, args ...any) {
			line := rule.keyLines[key]
			if line == 0 {
				line = rule.line
			}
			out = append(out, LintError{Line: line, Message: fmt.Sprintf(format, args...)})
		}
		if rule.ID == "" {
			add("id", "id is required")
		} else if seen[rule.ID] {
			add("id", "duplicate id %q", rule.ID)
		}
		seen[rule.ID] = true
		if !ruleTypes[rule.Type] {
			add("type", "unknown type %q", rule.Type)
			continue
		}
		switch rule.Severity {
		case "", "error", "warning", "info":
		default:
			add("severity", "unknown severity %q", rule.Severity)
		}
		switch rule.Scope {
		case "", "response", "host":
		default:
			add("scope", "unknown scope %q", rule.Scope)
		}
		for _, tag := range rule.Tags {
			if strings.TrimSpace(tag) == "" {
				add("tags", "tags must not be empty")
				break
			}
		}
		lintWhen(rule, add)
		for _, key := range []string{rule.EnabledIf, rule.DisabledIf} {
			if _, ok := r.Decisions[key]; key != "" && !ok {
				add("enabled-if", "unknown decision %q", key)
			}
		}
		lintType(rule, add)
	}
	return out
}

func lintWhen(rule *Rule, add func(string, string, ...any)) {
	switch rule.When.Hop {
	case "", "final", "redirect", "any":
	default:
		add("when", "unknown hop %q", rule.When.Hop)
	}
	switch rule.When.Scheme {
	case "", "http", "https":
	default:
		add("when", "unknown scheme %q", rule.When.Scheme)
	}
	switch rule.When.Kind {
	case "", "page", "probe":
	default:
		add("when", "unknown kind %q", rule.When.Kind)
	}
}

func lintType(rule *Rule, add func(string, string, ...any)) {
	switch rule.Type {
	case "header":
		if rule.Name == "" {
			add("name", "name is required")
		}
		if rule.Count == nil && rule.Value == nil && rule.Contains == "" && rule.AbsentText == "" {
			add("", "header rule needs one of count, value, contains, absent-text")
		}
		if rule.Value != nil {
			re, err := regexp.Compile(rule.Value.Regex)
			if err != nil {
				add("value", "regex: %v", err)
			}
			rule.Value.re = re
		}
	case "proto", "status":
		if len(rule.Expect) == 0 {
			add("", "expect is required")
		}
	case "redirect":
		if rule.From == "" || rule.To == "" {
			add("", "from and to are required")
		}
	case "subresource-scheme", "link-scheme":
		if rule.Forbid == "" {
			add("", "forbid is required")
		}
	case "tls":
		if len(rule.Accept) == 0 && len(rule.Refuse) == 0 {
			add("", "needs accept or refuse")
		}
		for _, name := range append(slices.Clone(rule.Accept), rule.Refuse...) {
			if _, ok := tlsVersions[name]; !ok {
				add("", "unknown TLS version %q, want 1.0, 1.1, 1.2 or 1.3", name)
			}
		}
	case "certificate":
		if !rule.Verify && len(rule.Names) == 0 && rule.MinDays <= 0 {
			add("", "certificate rule needs one of verify, names, min-days")
		}
	}
}

package sitecheck

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/andybalholm/cascadia"
	"github.com/foomo/walker/go/internal/vo"
)

// Source says where a reference rule reads urls from: the attribute attr of the
// elements that select matches, or the values of the keys in jsonld inside the
// JSON-LD of the selected script elements.
type Source struct {
	Select string     `yaml:"select"`
	Attr   string     `yaml:"attr"`
	JSONLD StringList `yaml:"jsonld"`
}

type referenceValue struct{ label, raw string }

func (s Source) values(doc *goquery.Document) []referenceValue {
	var out []referenceValue
	doc.Find(s.Select).Each(func(_ int, el *goquery.Selection) {
		if len(s.JSONLD) == 0 {
			if value, ok := el.Attr(s.Attr); ok {
				out = append(out, referenceValue{s.Select + " " + s.Attr, value})
			}
			return
		}
		var data any
		if err := json.Unmarshal([]byte(el.Text()), &data); err != nil {
			return
		}
		walkJSONLD(data, s.JSONLD, func(key, value string) {
			out = append(out, referenceValue{"jsonld " + key, value})
		})
	})
	return out
}

func walkJSONLD(node any, keys StringList, emit func(key, value string)) {
	switch v := node.(type) {
	case map[string]any:
		for key, child := range v {
			if keys.contains(key) {
				switch c := child.(type) {
				case string:
					emit(key, c)
				case []any:
					for _, item := range c {
						if s, ok := item.(string); ok {
							emit(key, s)
						}
					}
				}
			}
			walkJSONLD(child, keys, emit)
		}
	case []any:
		for _, child := range v {
			walkJSONLD(child, keys, emit)
		}
	}
}

func (s StringList) contains(v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// checkReference runs a reference rule on a page. Relative values resolve
// against the page, values that are not http(s) urls are left alone.
func (rule *Rule) checkReference(doc *goquery.Document, pageURL *url.URL) []vo.CheckFinding {
	var out []vo.CheckFinding
	for _, source := range rule.Sources {
		for _, ref := range source.values(doc) {
			resolved, err := pageURL.Parse(strings.TrimSpace(ref.raw))
			if err != nil {
				continue
			}
			if rule.Self {
				out = append(out, rule.checkSelf(pageURL, ref.label, ref.raw, resolved)...)
				continue
			}
			out = append(out, rule.checkURLValue(pageURL.String(), ref.label, ref.raw, resolved)...)
		}
	}
	return out
}

func (rule *Rule) checkSelf(pageURL *url.URL, label, raw string, resolved *url.URL) []vo.CheckFinding {
	if resolved.Scheme != "http" && resolved.Scheme != "https" || sameURL(resolved, pageURL) {
		return nil
	}
	return []vo.CheckFinding{rule.finding(pageURL.String(), "%s=%s is not the page's own url", label, raw)}
}

// checkURLValue applies forbid-url and require-url to one resolved value.
func (rule *Rule) checkURLValue(subject, label, raw string, resolved *url.URL) []vo.CheckFinding {
	if resolved.Scheme != "http" && resolved.Scheme != "https" || ignored(resolved.String(), rule.Ignore) {
		return nil
	}
	var out []vo.CheckFinding
	if rule.forbidRe != nil && rule.forbidRe.MatchString(resolved.String()) {
		out = append(out, rule.finding(subject, "%s=%s matches the forbidden pattern", label, raw))
	}
	if rule.requireRe != nil && !rule.requireRe.MatchString(resolved.String()) {
		out = append(out, rule.finding(subject, "%s=%s does not match the required pattern", label, raw))
	}
	return out
}

func lintURLPatterns(rule *Rule, add func(string, string, ...any)) {
	var err error
	if rule.ForbidURL != "" {
		if rule.forbidRe, err = regexp.Compile(rule.ForbidURL); err != nil {
			add("forbid-url", "regex: %v", err)
		}
	}
	if rule.RequireURL != "" {
		if rule.requireRe, err = regexp.Compile(rule.RequireURL); err != nil {
			add("require-url", "regex: %v", err)
		}
	}
	if rule.ForbidURL == "" && rule.RequireURL == "" {
		add("", "needs forbid-url or require-url")
	}
}

func lintReference(rule *Rule, add func(string, string, ...any)) {
	if !rule.Self {
		lintURLPatterns(rule, add)
	} else if rule.ForbidURL != "" || rule.RequireURL != "" {
		add("self", "self is exclusive with forbid-url and require-url")
	}
	if len(rule.Sources) == 0 {
		add("sources", "sources is required")
	}
	for _, s := range rule.Sources {
		if _, err := cascadia.Compile(s.Select); err != nil || strings.TrimSpace(s.Select) == "" {
			add("sources", "invalid selector %q", s.Select)
		}
		switch {
		case s.Attr != "" && len(s.JSONLD) > 0:
			add("sources", "%q takes attr or jsonld, not both", s.Select)
		case s.Attr == "" && len(s.JSONLD) == 0:
			add("sources", "%q needs attr or jsonld", s.Select)
		}
	}
}

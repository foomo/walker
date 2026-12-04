package sitecheck

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/andybalholm/cascadia"
	"github.com/foomo/walker/go/internal/vo"
)

// Source says where a rule reads values from: the attribute attr of the
// elements that select matches, their text, or the values of the keys in jsonld
// inside the JSON-LD of the selected script elements (select defaults to the
// JSON-LD scripts, in-type limits the keys to entities of those @types).
// regex keeps the first capture group (the whole match without one) of each
// value and drops the values it does not match.
type Source struct {
	Select string     `yaml:"select"`
	Attr   string     `yaml:"attr"`
	Text   bool       `yaml:"text"`
	JSONLD StringList `yaml:"jsonld"`
	InType StringList `yaml:"in-type"`
	Regex  string     `yaml:"regex"`
	// Normalize replaces the normalize of the rule for this source
	Normalize StringList `yaml:"normalize"`

	re *regexp.Regexp
}

const jsonldSelector = `script[type="application/ld+json"]`

type referenceValue struct{ label, raw string }

func (s Source) selector() string {
	if s.Select == "" && len(s.JSONLD) > 0 {
		return jsonldSelector
	}
	return s.Select
}

// values reads the values of the source; numbers and booleans of JSON-LD only
// count with scalars, the url rules read strings.
func (s Source) values(doc *goquery.Document, scalars bool) []referenceValue {
	var out []referenceValue
	selector := s.selector()
	doc.Find(selector).Each(func(_ int, el *goquery.Selection) {
		switch {
		case len(s.JSONLD) > 0:
			var data any
			if err := json.Unmarshal([]byte(el.Text()), &data); err != nil {
				return
			}
			walkJSONLD(data, s.JSONLD, s.InType, scalars, func(key, value string) {
				out = append(out, referenceValue{"jsonld " + key, value})
			})
		case s.Text:
			out = append(out, referenceValue{selector + " text", collapseSpace(el.Text())})
		default:
			if value, ok := el.Attr(s.Attr); ok {
				out = append(out, referenceValue{selector + " " + s.Attr, value})
			}
		}
	})
	if s.re == nil {
		return out
	}
	kept := out[:0]
	for _, v := range out {
		m := s.re.FindStringSubmatch(v.raw)
		switch {
		case m == nil:
		case len(m) > 1:
			kept = append(kept, referenceValue{v.label, m[1]})
		default:
			kept = append(kept, referenceValue{v.label, m[0]})
		}
	}
	return kept
}

func walkJSONLD(node any, keys, types StringList, scalars bool, emit func(key, value string)) {
	var walk func(node any, inType bool)
	walk = func(node any, inType bool) {
		switch v := node.(type) {
		case map[string]any:
			inType = inType || len(types) == 0 || ldTypeMatches(v["@type"], types)
			for key, child := range v {
				if inType && keys.contains(key) {
					emitJSONLD(key, child, scalars, emit)
				}
				walk(child, inType)
			}
		case []any:
			for _, child := range v {
				walk(child, inType)
			}
		}
	}
	walk(node, len(types) == 0)
}

func emitJSONLD(key string, child any, scalars bool, emit func(key, value string)) {
	switch c := child.(type) {
	case string:
		emit(key, c)
	case float64:
		if scalars {
			emit(key, strconv.FormatFloat(c, 'f', -1, 64))
		}
	case bool:
		if scalars {
			emit(key, strconv.FormatBool(c))
		}
	case []any:
		for _, item := range c {
			emitJSONLD(key, item, scalars, emit)
		}
	}
}

func ldTypeMatches(t any, types StringList) bool {
	switch v := t.(type) {
	case string:
		return types.contains(v)
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && types.contains(s) {
				return true
			}
		}
	}
	return false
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
		for _, ref := range source.values(doc, false) {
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
		if s.Text || s.Regex != "" || len(s.InType) > 0 {
			add("sources", "%q: text, regex and in-type are not for reference rules", s.Select)
		}
		switch {
		case s.Attr != "" && len(s.JSONLD) > 0:
			add("sources", "%q takes attr or jsonld, not both", s.Select)
		case s.Attr == "" && len(s.JSONLD) == 0:
			add("sources", "%q needs attr or jsonld", s.Select)
		}
	}
}

package sitecheck

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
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
	// Header reads the lines of a response header of the page, in equal and
	// text rules: a source that needs no select
	Header string `yaml:"header"`
	// URL reads the url of the page itself, in equal and text rules; regex and
	// map pick and rename parts of it
	URL    bool       `yaml:"url"`
	Select string     `yaml:"select"`
	Attr   string     `yaml:"attr"`
	Text   bool       `yaml:"text"`
	JSONLD StringList `yaml:"jsonld"`
	InType StringList `yaml:"in-type"`
	Regex  string     `yaml:"regex"`
	// Normalize replaces the normalize of the rule for this source
	Normalize StringList `yaml:"normalize"`
	// Raw keeps the text of a text source as it is, without collapsing whitespace
	Raw bool `yaml:"raw"`
	// Map replaces a value, after regex, that equals a key
	Map map[string]string `yaml:"map"`

	re  *regexp.Regexp
	sel cascadia.Selector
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
	return s.valuesIn(doc, scalars, nil, nil)
}

// valuesIn is values for a source that may read the response headers and the
// url of the page
func (s Source) valuesIn(doc *goquery.Document, scalars bool, headers http.Header, page *url.URL) []referenceValue {
	var out []referenceValue
	selector := s.selector()
	if s.URL {
		if page != nil {
			out = append(out, referenceValue{"url", page.String()})
		}
		return s.refine(out)
	}
	if s.Header != "" {
		for _, line := range headers[http.CanonicalHeaderKey(s.Header)] {
			out = append(out, referenceValue{"header " + s.Header, line})
		}
		return s.refine(out)
	}
	doc.FindMatcher(s.sel).Each(func(_ int, el *goquery.Selection) {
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
			text := el.Text()
			if !s.Raw {
				text = collapseSpace(text)
			}
			out = append(out, referenceValue{selector + " text", text})
		default:
			if value, ok := el.Attr(s.Attr); ok {
				out = append(out, referenceValue{selector + " " + s.Attr, value})
			}
		}
	})
	return s.refine(out)
}

// refine applies regex and map to the values read
func (s Source) refine(out []referenceValue) []referenceValue {
	if s.re != nil {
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
		out = kept
	}
	if len(s.Map) > 0 {
		for i, v := range out {
			if to, ok := s.Map[strings.TrimSpace(v.raw)]; ok {
				out[i].raw = to
			}
		}
	}
	return out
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
	return slices.Contains(s, v)
}

// checkReference runs a reference rule on a page. Relative values resolve
// against the page, values that are not http(s) urls are left alone.
func (rule *Rule) checkReference(doc *goquery.Document, pageURL *url.URL) []vo.CheckFinding {
	var out []vo.CheckFinding
	for _, source := range rule.Sources {
		for _, ref := range source.referenceValues(doc) {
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
	if rule.AllowFile != "" && rule.list == nil {
		out = append(out, rule.finding(pageURL.String(), "allow-file %s: the list was not loaded, load the rule file with LoadFile", rule.AllowFile))
	}
	return out
}

func fragmentOnly(raw string) bool {
	raw = strings.TrimSpace(raw)
	return raw == "" || strings.HasPrefix(raw, "#")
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
	if rule.Own && !ownsHost(rule.When.ownHosts, resolved.Host) {
		return nil
	}
	var out []vo.CheckFinding
	if rule.paramPolicy {
		out = append(out, rule.checkParams(subject, label, raw, resolved)...)
	}
	if rule.forbidRe != nil && rule.forbidRe.MatchString(resolved.String()) {
		out = append(out, rule.finding(subject, "%s=%s matches the forbidden pattern", label, raw))
	}
	if rule.requireRe != nil && !rule.requireRe.MatchString(resolved.String()) {
		out = append(out, rule.finding(subject, "%s=%s does not match the required pattern", label, raw))
	}
	if base, err := url.Parse(subject); err == nil && rule.AllowFile != "" && rule.list != nil && !fragmentOnly(raw) && !rule.list.contains(resolved, base) {
		out = append(out, rule.finding(subject, "%s=%s is not in %s", label, raw, rule.AllowFile))
	}
	return out
}

// checkParams reports every query key of the value that allow-params does not
// list, each once
func (rule *Rule) checkParams(subject, label, raw string, resolved *url.URL) []vo.CheckFinding {
	var out []vo.CheckFinding
	var seen []string
	for _, p := range queryPairs(resolved.RawQuery) {
		if rule.AllowParams.contains(p.key) || slices.Contains(seen, p.key) {
			continue
		}
		seen = append(seen, p.key)
		out = append(out, rule.finding(subject, "%s=%s has the query parameter %s, only %s are allowed", label, raw, p.key, allowedList(rule.AllowParams)))
	}
	return out
}

func lintURLPatterns(rule *Rule, l *linter) {
	var err error
	if rule.ForbidURL != "" {
		if rule.forbidRe, err = regexp.Compile(rule.ForbidURL); err != nil {
			l.addf("forbid-url", "regex: %v", err)
		}
	}
	if rule.RequireURL != "" {
		if rule.requireRe, err = regexp.Compile(rule.RequireURL); err != nil {
			l.addf("require-url", "regex: %v", err)
		}
	}
	if rule.ForbidURL == "" && rule.RequireURL == "" && rule.AllowFile == "" && rule.RequireFile == "" && !rule.Absolute && !rule.paramPolicy {
		l.addf("", "needs forbid-url, require-url, allow-file, allow-params, require-file or absolute")
	}
}

func lintReference(rule *Rule, l *linter) {
	if !rule.Self {
		lintURLPatterns(rule, l)
	} else if rule.ForbidURL != "" || rule.RequireURL != "" {
		l.addf("self", "self is exclusive with forbid-url and require-url")
	}
	if rule.Self && (rule.AllowFile != "" || rule.paramPolicy) {
		l.addf("self", "self is exclusive with allow-file and allow-params")
	}
	if len(rule.Sources) == 0 {
		l.addf("sources", "sources is required")
	}
	for i := range rule.Sources {
		s := &rule.Sources[i]
		if s.Header != "" || s.URL {
			l.addf("sources", "a header or url source is for equal and text rules, not reference")
			continue
		}
		var ok bool
		if s.sel, ok = compileSelector(s.Select); !ok {
			l.addf("sources", "invalid selector %q", s.Select)
		}
		if s.Text || s.Regex != "" || len(s.InType) > 0 {
			l.addf("sources", "%q: text, regex and in-type are not for reference rules", s.Select)
		}
		switch {
		case s.Attr != "" && len(s.JSONLD) > 0:
			l.addf("sources", "%q takes attr or jsonld, not both", s.Select)
		case s.Attr == "" && len(s.JSONLD) == 0:
			l.addf("sources", "%q needs attr or jsonld", s.Select)
		}
	}
}

// referenceValues are the values of the source; a srcset gives one value per
// candidate url, not its descriptors
func (s Source) referenceValues(doc *goquery.Document) []referenceValue {
	values := s.values(doc, false)
	if s.Attr != "srcset" {
		return values
	}
	var out []referenceValue
	for _, v := range values {
		for _, candidate := range srcsetURLs(v.raw) {
			out = append(out, referenceValue{label: v.label, raw: candidate})
		}
	}
	return out
}

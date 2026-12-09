package sitecheck

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
)

// USP says where the first selling point of a text ends: the part after the
// first separator has to end within the first Within characters.
type USP struct {
	Separator string `yaml:"separator"`
	Within    int    `yaml:"within"`
}

var defaultSeparators = []string{"|", "-", "–", "—", ":"}

var artefactWords = regexp.MustCompile(`\b(?:undefined|null|NaN)\b`)

var artefactLiterals = []string{"{{", "}}", "%s", "%d", "[object Object]"}

var doubledSpace = regexp.MustCompile(`\s{2,}`)

func (rule *Rule) checkText(doc *goquery.Document, pageURL *url.URL, headers http.Header) ([]vo.CheckFinding, bool) {
	page := pageURL.String()
	source := rule.Sources[0]
	values := source.valuesIn(doc, true, headers)
	if len(values) == 0 {
		if rule.Optional {
			return nil, false
		}
		return []vo.CheckFinding{rule.finding(page, "%s: no value found", source.describe())}, true
	}
	var out []vo.CheckFinding
	add := func(format string, args ...any) { out = append(out, rule.finding(page, format, args...)) }
	what := source.describe()
	if rule.One && len(values) != 1 {
		add("%s: %d values, want 1", what, len(values))
	}
	if rule.Distinct {
		counts := map[string]int{}
		var order []string
		for _, v := range values {
			value := normalize(v.raw, rule.modes(source))
			if counts[value]++; counts[value] == 2 {
				order = append(order, value)
			}
		}
		for _, value := range order {
			add("%s: %q appears %d times", what, shorten(value), counts[value])
		}
	}
	for _, v := range values {
		value := normalize(v.raw, rule.modes(source))
		length := utf8.RuneCountInString(value)
		switch {
		case rule.NonEmpty && value == "":
			add("%s is empty", what)
		case len(rule.Equals) > 0 && !slices.Contains(rule.Equals, value):
			add("%s is %q, want %s", what, shorten(value), strings.Join(rule.Equals, " or "))
		}
		if rule.matchRe != nil && !rule.matchRe.MatchString(value) {
			add("%s %q does not match %s", what, shorten(value), rule.Match)
		}
		if rule.forbidTextRe != nil && rule.forbidTextRe.MatchString(value) {
			add("%s %q matches the forbidden pattern %s", what, shorten(value), rule.Forbid)
		}
		if len(rule.StartsWith) > 0 && !slices.ContainsFunc(rule.StartsWith, func(p string) bool { return strings.HasPrefix(value, p) }) {
			add("%s %q does not start with %s", what, shorten(value), quoteValues(rule.StartsWith))
		}
		if len(rule.EndsWith) > 0 && !slices.ContainsFunc(rule.EndsWith, func(p string) bool { return strings.HasSuffix(value, p) }) {
			add("%s %q does not end with %s", what, shorten(value), quoteValues(rule.EndsWith))
		}
		if rule.MinLength != nil && length < *rule.MinLength {
			add("%s is %d characters, at least %d: %q", what, length, *rule.MinLength, shorten(value))
		}
		if rule.MaxLength != nil && length > *rule.MaxLength {
			add("%s is %d characters, at most %d: %q", what, length, *rule.MaxLength, shorten(value))
		}
		if rule.Artefacts {
			for _, problem := range artefacts(v.raw, rule.separators()) {
				add("%s %q has %s", what, shorten(value), problem)
			}
		}
		if rule.USP != nil {
			switch end, ok := uspEnd(value, rule.USP.Separator); {
			case !ok:
				add("%s %q has no USP after %q", what, shorten(value), rule.USP.Separator)
			case end > rule.USP.Within:
				add("%s: the first USP ends at %d, within %d is wanted: %q", what, end, rule.USP.Within, shorten(value))
			}
		}
	}
	return out, true
}

func (rule *Rule) separators() []string {
	if len(rule.Separators) > 0 {
		return rule.Separators
	}
	return defaultSeparators
}

// artefacts names what in a generated value is left over from its template
func artefacts(raw string, separators []string) []string {
	var out []string
	if w := artefactWords.FindString(raw); w != "" {
		out = append(out, "the word "+w)
	}
	for _, lit := range artefactLiterals {
		if strings.Contains(raw, lit) {
			out = append(out, lit)
		}
	}
	trimmed := strings.TrimSpace(raw)
	for _, sep := range separators {
		quoted := regexp.QuoteMeta(sep)
		if regexp.MustCompile(quoted + `\s*` + quoted).MatchString(trimmed) {
			out = append(out, "a doubled "+sep)
		}
		if strings.HasPrefix(trimmed, sep) {
			out = append(out, "a leading "+sep)
		}
		if strings.HasSuffix(trimmed, sep) {
			out = append(out, "a trailing "+sep)
		}
	}
	if doubledSpace.MatchString(trimmed) {
		out = append(out, "doubled whitespace")
	}
	return out
}

// uspEnd is the length in characters of the text up to the end of its first USP
func uspEnd(text, separator string) (int, bool) {
	parts := strings.Split(text, separator)
	if len(parts) < 2 || strings.TrimSpace(parts[1]) == "" {
		return 0, false
	}
	return utf8.RuneCountInString(strings.TrimRight(strings.Join(parts[:2], separator), " ")), true
}

var textOnlyKeys = []struct {
	key string
	set func(*Rule) bool
}{
	{"one", func(r *Rule) bool { return r.One }},
	{"non-empty", func(r *Rule) bool { return r.NonEmpty }},
	{"distinct", func(r *Rule) bool { return r.Distinct }},
	{"equals", func(r *Rule) bool { return len(r.Equals) > 0 }},
	{"starts-with", func(r *Rule) bool { return len(r.StartsWith) > 0 }},
	{"ends-with", func(r *Rule) bool { return len(r.EndsWith) > 0 }},
	{"min-length", func(r *Rule) bool { return r.MinLength != nil }},
	{"artefacts", func(r *Rule) bool { return r.Artefacts }},
	{"separators", func(r *Rule) bool { return len(r.Separators) > 0 }},
	{"usp", func(r *Rule) bool { return r.USP != nil }},
}

func lintTemplateKeys(rule *Rule, add func(string, string, ...any)) {
	if rule.Type != "template" {
		for _, k := range []struct {
			key string
			set bool
		}{
			{"template", rule.Template != ""}, {"actual", rule.Actual != nil}, {"slots", len(rule.Slots) > 0},
			{"shorten", rule.Shorten != ""}, {"shorten-slots", len(rule.ShortenSlots) > 0},
			{"separator", rule.Separator != ""}, {"keep-segments", rule.KeepSegments != nil},
		} {
			if k.set {
				add(k.key, "%s is only for template rules", k.key)
			}
		}
	}
	if rule.MaxLength != nil && *rule.MaxLength < 1 {
		add("max-length", "max-length must be positive")
	}
	if rule.MinLength != nil && *rule.MinLength < 0 {
		add("min-length", "min-length must not be negative")
	}
}

func lintTextKeys(rule *Rule, add func(string, string, ...any)) {
	if rule.Type != "text" {
		for _, k := range textOnlyKeys {
			if k.set(rule) {
				add(k.key, "%s is only for text rules", k.key)
			}
		}
	}
	if rule.Type != "text" && rule.Type != "template" && rule.MaxLength != nil {
		add("max-length", "max-length is only for text and template rules")
	}
}

func lintText(rule *Rule, add func(string, string, ...any)) {
	if len(rule.Sources) != 1 {
		add("sources", "text takes exactly one source")
	}
	for _, s := range rule.Sources {
		if rule.Artefacts && s.Text && !s.Raw {
			add("sources", "artefacts reads the text as is, set raw: true on the source of %q", s.selector())
		}
	}
	if rule.MinLength != nil && rule.MaxLength != nil && *rule.MinLength > *rule.MaxLength {
		add("min-length", "min-length is above max-length")
	}
	if rule.USP != nil && (rule.USP.Separator == "" || rule.USP.Within <= 0) {
		add("usp", "usp needs a separator and a positive within")
	}
	var err error
	if rule.Match != "" {
		if rule.matchRe, err = regexp.Compile(rule.Match); err != nil {
			add("match", "regex: %v", err)
		}
	}
	if rule.Forbid != "" {
		if rule.forbidTextRe, err = regexp.Compile(rule.Forbid); err != nil {
			add("forbid", "regex: %v", err)
		}
	}
}

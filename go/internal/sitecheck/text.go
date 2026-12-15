package sitecheck

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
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

type separator struct {
	text    string
	doubled *regexp.Regexp
}

func newSeparators(texts []string) []separator {
	out := make([]separator, len(texts))
	for i, text := range texts {
		quoted := regexp.QuoteMeta(text)
		out[i] = separator{text, regexp.MustCompile(quoted + `\s*` + quoted)}
	}
	return out
}

var defaultSeparators = newSeparators([]string{"|", "-", "–", "—", ":"})

var artefactWords = regexp.MustCompile(`\b(?:undefined|null|NaN)\b`)

var artefactLiterals = []string{"{{", "}}", "%s", "%d", "[object Object]"}

var doubledSpace = regexp.MustCompile(`\s{2,}`)

func (rule *Rule) checkText(doc *goquery.Document, pageURL *url.URL, headers http.Header) ([]vo.CheckFinding, bool) {
	page := pageURL.String()
	source := rule.Sources[0]
	values := source.valuesIn(doc, true, headers, pageURL)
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
		if rule.DistinctWords {
			for _, word := range repeatedWords(value) {
				add("%s %q repeats the word %q", what, shorten(value), word)
			}
		}
		if rule.Artefacts {
			for _, problem := range artefacts(v.raw, rule.separators) {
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

// artefacts names what in a generated value is left over from its template
func artefacts(raw string, separators []separator) []string {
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
		if sep.doubled.MatchString(trimmed) {
			out = append(out, "a doubled "+sep.text)
		}
		if strings.HasPrefix(trimmed, sep.text) {
			out = append(out, "a leading "+sep.text)
		}
		if strings.HasSuffix(trimmed, sep.text) {
			out = append(out, "a trailing "+sep.text)
		}
	}
	if doubledSpace.MatchString(trimmed) {
		out = append(out, "doubled whitespace")
	}
	return out
}

// repeatedWords are the words of three or more characters that a value has more
// than once, ignoring case: "Air Max Schwarz in Schwarz" repeats "schwarz"
func repeatedWords(value string) []string {
	counts := map[string]int{}
	var out []string
	for _, word := range strings.FieldsFunc(strings.ToLower(value), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if utf8.RuneCountInString(word) < 3 {
			continue
		}
		if counts[word]++; counts[word] == 2 {
			out = append(out, word)
		}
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

func lintTemplateKeys(rule *Rule, l *linter) {
	if rule.Type != RuleTypeTemplate {
		l.onlyFor("template rules",
			keySet{"template", rule.Template != ""}, keySet{"actual", rule.Actual != nil}, keySet{"slots", len(rule.Slots) > 0},
			keySet{"shorten", rule.Shorten != ""}, keySet{"shorten-slots", len(rule.ShortenSlots) > 0},
			keySet{"separator", rule.Separator != ""}, keySet{"keep-segments", rule.KeepSegments != nil})
	}
	if rule.MaxLength != nil && *rule.MaxLength < 1 {
		l.addf("max-length", "max-length must be positive")
	}
	if rule.MinLength != nil && *rule.MinLength < 0 {
		l.addf("min-length", "min-length must not be negative")
	}
}

func lintTextKeys(rule *Rule, l *linter) {
	if rule.Type != RuleTypeText {
		l.onlyFor("text rules",
			keySet{"one", rule.One}, keySet{"non-empty", rule.NonEmpty}, keySet{"distinct", rule.Distinct}, keySet{"distinct-words", rule.DistinctWords},
			keySet{"equals", len(rule.Equals) > 0}, keySet{"starts-with", len(rule.StartsWith) > 0}, keySet{"ends-with", len(rule.EndsWith) > 0},
			keySet{"min-length", rule.MinLength != nil}, keySet{"artefacts", rule.Artefacts},
			keySet{"separators", len(rule.Separators) > 0}, keySet{"usp", rule.USP != nil})
	}
	if rule.Type != RuleTypeText && rule.Type != RuleTypeTemplate && rule.MaxLength != nil {
		l.addf("max-length", "max-length is only for text and template rules")
	}
}

func lintText(rule *Rule, l *linter) {
	if len(rule.Sources) != 1 {
		l.addf("sources", "text takes exactly one source")
	}
	for _, s := range rule.Sources {
		if rule.Artefacts && s.Text && !s.Raw {
			l.addf("sources", "artefacts reads the text as is, set raw: true on the source of %q", s.selector())
		}
	}
	if rule.MinLength != nil && rule.MaxLength != nil && *rule.MinLength > *rule.MaxLength {
		l.addf("min-length", "min-length is above max-length")
	}
	if rule.USP != nil && (rule.USP.Separator == "" || rule.USP.Within <= 0) {
		l.addf("usp", "usp needs a separator and a positive within")
	}
	rule.separators = defaultSeparators
	if len(rule.Separators) > 0 {
		rule.separators = newSeparators(rule.Separators)
	}
	var err error
	if rule.Match != "" {
		if rule.matchRe, err = regexp.Compile(rule.Match); err != nil {
			l.addf("match", "regex: %v", err)
		}
	}
	if rule.Forbid != "" {
		if rule.forbidTextRe, err = regexp.Compile(rule.Forbid); err != nil {
			l.addf("forbid", "regex: %v", err)
		}
	}
}

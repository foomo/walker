package sitecheck

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
	"golang.org/x/net/html"
)

// checkContent runs the rules that read the values of one page: equal, oracle,
// count, noscript and jsonld. handled is false for every other type; ran says
// whether the rule had anything to check on the page.
func (r *Rules) checkContent(rule *Rule, doc *goquery.Document, pageURL *url.URL, headers http.Header) (findings []vo.CheckFinding, ran, handled bool) {
	handled = true
	switch rule.Type {
	case RuleTypeEqual:
		findings, ran = rule.checkEqual(doc, pageURL, headers)
	case RuleTypeOracle:
		findings, ran = rule.checkOracle(doc, pageURL, r.oracleFor(pageURL))
	case RuleTypeCount:
		findings, ran = rule.checkCount(doc, pageURL)
	case RuleTypeNoscript:
		findings, ran = rule.checkNoscript(doc, pageURL), true
	case RuleTypeJSONLD:
		findings, ran = rule.checkJSONLD(doc, pageURL), true
	case RuleTypeText:
		findings, ran = rule.checkText(doc, pageURL, headers)
	case RuleTypeTemplate:
		findings, ran = rule.checkTemplate(doc, pageURL)
	case RuleTypeUnique:
		// judged by CheckCrossPage once all pages are collected
	case RuleTypeSize:
		findings, ran = rule.checkSize(doc, pageURL)
	case RuleTypeNesting:
		findings, ran = rule.checkNesting(doc, pageURL)
	case RuleTypeCanonicalOf:
		findings, ran = rule.checkCanonicalOf(doc, pageURL), true
	default:
		handled = false
	}
	return findings, ran, handled
}

func (s Source) describe() string {
	switch {
	case len(s.JSONLD) > 0:
		d := "jsonld " + strings.Join(s.JSONLD, ",")
		if len(s.InType) > 0 {
			d += " of " + strings.Join(s.InType, ",")
		}
		return d
	case s.Header != "":
		return "header " + s.Header
	case s.URL:
		return "url"
	case s.Text:
		return s.selector() + " text"
	}
	return s.selector() + " " + s.Attr
}

// modes are the normalizations of a source: its own, else the rule's
func (rule *Rule) modes(s Source) StringList {
	if len(s.Normalize) > 0 {
		return s.Normalize
	}
	return rule.Normalize
}

// sourceValues are the distinct normalized values of a source.
func (rule *Rule) sourceValues(doc *goquery.Document, s Source) []string {
	return rule.sourceValuesIn(doc, s, nil, nil)
}

func (rule *Rule) sourceValuesIn(doc *goquery.Document, s Source, headers http.Header, page *url.URL) []string {
	return distinctSorted(normalizeAll(s.valuesIn(doc, true, headers, page), rule.modes(s)))
}

func (rule *Rule) checkEqual(doc *goquery.Document, pageURL *url.URL, headers http.Header) ([]vo.CheckFinding, bool) {
	page := pageURL.String()
	values := make([][]string, len(rule.Sources))
	missing := false
	for i, s := range rule.Sources {
		values[i] = rule.sourceValuesIn(doc, s, headers, pageURL)
		missing = missing || len(values[i]) == 0
	}
	var out []vo.CheckFinding
	if missing {
		if rule.Optional {
			return nil, false
		}
		for i, s := range rule.Sources {
			if len(values[i]) == 0 {
				out = append(out, rule.finding(page, "%s: no value found", s.describe()))
			}
		}
		return out, true
	}
	for i := 1; i < len(values); i++ {
		if !slices.Equal(values[0], values[i]) {
			out = append(out, rule.finding(page, "%s is %s but %s is %s",
				rule.Sources[0].describe(), quoteValues(values[0]), rule.Sources[i].describe(), quoteValues(values[i])))
		}
	}
	return out, true
}

func quoteValues(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = strconv.Quote(v)
	}
	return strings.Join(quoted, ", ")
}

func (rule *Rule) checkOracle(doc *goquery.Document, pageURL *url.URL, entry map[string]any) ([]vo.CheckFinding, bool) {
	expected, ok := entry[rule.Field]
	if !ok {
		return nil, false
	}
	page := pageURL.String()
	want := normalize(oracleString(expected), rule.modes(rule.Sources[0]))
	got := rule.sourceValues(doc, rule.Sources[0])
	if len(got) == 0 {
		if rule.Optional {
			return nil, false
		}
		return []vo.CheckFinding{rule.finding(page, "%s: no value found, the oracle has %s %q", rule.Sources[0].describe(), rule.Field, want)}, true
	}
	var out []vo.CheckFinding
	for _, g := range got {
		switch {
		case rule.contains() && !strings.Contains(g, want):
			out = append(out, rule.finding(page, "%s does not contain the %s of the oracle: %q", rule.Sources[0].describe(), rule.Field, shorten(want)))
		case !rule.contains() && g != want:
			out = append(out, rule.finding(page, "%s is %q but the %s of the oracle is %q", rule.Sources[0].describe(), shorten(g), rule.Field, shorten(want)))
		}
	}
	return out, true
}

func (rule *Rule) contains() bool { return len(rule.Expect) == 1 && rule.Expect[0] == "contains" }

func shorten(s string) string {
	const limit = 80
	if r := []rune(s); len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return s
}

func oracleString(v any) string {
	switch n := v.(type) {
	case string:
		return n
	case float64:
		return strconv.FormatFloat(n, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// oracleFor finds the entry of a page by its url, then by path and query, then
// by path; a path matches with or without a trailing slash.
func (r *Rules) oracleFor(pageURL *url.URL) map[string]any {
	if len(r.Oracle) == 0 {
		return nil
	}
	full := *pageURL
	full.Fragment, full.User = "", nil
	keys := []string{full.String()}
	path := pageURL.EscapedPath()
	if path == "" {
		path = "/"
	}
	if pageURL.RawQuery != "" {
		keys = append(keys, path+"?"+pageURL.RawQuery)
	}
	keys = append(keys, path)
	if trimmed := strings.TrimSuffix(path, "/"); trimmed != path && trimmed != "" {
		keys = append(keys, trimmed)
	} else if trimmed == path {
		keys = append(keys, path+"/")
	}
	for _, key := range keys {
		if entry, ok := r.Oracle[key]; ok {
			return entry
		}
	}
	return nil
}

func (rule *Rule) checkCount(doc *goquery.Document, pageURL *url.URL) ([]vo.CheckFinding, bool) {
	page := pageURL.String()
	n := len(rule.selected(doc))
	what := strings.Join(rule.Select, ", ")
	var out []vo.CheckFinding
	if rule.Count != nil && n != *rule.Count {
		out = append(out, rule.finding(page, "%d × %s, want %d", n, what, *rule.Count))
	}
	if rule.Min != nil && n < *rule.Min {
		out = append(out, rule.finding(page, "%d × %s, at least %d", n, what, *rule.Min))
	}
	if rule.Max != nil && n > *rule.Max {
		out = append(out, rule.finding(page, "%d × %s, at most %d", n, what, *rule.Max))
	}
	if rule.Declared != nil {
		declared, found := declaredCount(doc, *rule.Declared)
		switch {
		case !found && rule.Optional:
		case !found:
			out = append(out, rule.finding(page, "no declared count at %s", rule.Declared.describe()))
		case rule.atMost() && n > declared:
			out = append(out, rule.finding(page, "%d × %s, the page declares %d at most", n, what, declared))
		case !rule.atMost() && n != declared:
			out = append(out, rule.finding(page, "%d × %s, the page declares %d", n, what, declared))
		}
	}
	return out, true
}

func (rule *Rule) selected(doc *goquery.Document) map[*html.Node]bool {
	nodes := map[*html.Node]bool{}
	for _, sel := range rule.selectors {
		doc.FindMatcher(sel).Each(func(_ int, s *goquery.Selection) { nodes[s.Get(0)] = true })
	}
	return nodes
}

func (rule *Rule) atMost() bool { return len(rule.Expect) == 1 && rule.Expect[0] == "at-most" }

func declaredCount(doc *goquery.Document, s Source) (int, bool) {
	for _, v := range s.values(doc, true) {
		if n, ok := canonicalNumber(v.raw); ok {
			if i, err := strconv.Atoi(n); err == nil {
				return i, true
			}
		}
	}
	return 0, false
}

// checkNoscript reports the values of the sources that exist inside <noscript>
// only: parsers that run scripts see <noscript> as text, the same as crawlers
// that read the raw html, so what is only there is missing for them.
func (rule *Rule) checkNoscript(doc *goquery.Document, pageURL *url.URL) []vo.CheckFinding {
	var fragments []*goquery.Document
	doc.Find("noscript").Each(func(_ int, s *goquery.Selection) {
		if frag, err := goquery.NewDocumentFromReader(strings.NewReader(s.Text())); err == nil {
			fragments = append(fragments, frag)
		}
	})
	var out []vo.CheckFinding
	for _, source := range rule.Sources {
		outside := map[string]bool{}
		for _, v := range source.values(doc, true) {
			outside[normalize(v.raw, rule.modes(source))] = true
		}
		reported := map[string]bool{}
		for _, frag := range fragments {
			for _, v := range source.values(frag, true) {
				value := normalize(v.raw, rule.modes(source))
				if outside[value] || reported[value] {
					continue
				}
				reported[value] = true
				out = append(out, rule.finding(pageURL.String(), "%s %q exists only inside <noscript>", source.describe(), shorten(value)))
			}
		}
	}
	return out
}

var pageFetchingRules = []RuleType{RuleTypeParity, RuleTypeRendered}

func lintContent(rule *Rule, l *linter) {
	lintNormalize(rule.Normalize, l)
	for i := range rule.Sources {
		lintValueSource(&rule.Sources[i], l)
		if (rule.Sources[i].Header != "" || rule.Sources[i].URL) && rule.Type != RuleTypeEqual && rule.Type != RuleTypeText {
			l.addf("sources", "a header or url source is for equal and text rules, not %s", rule.Type)
		}
	}
	rule.selectors = l.selectors("select", rule.Select)
	sources := func(atLeast, atMost int) {
		switch n := len(rule.Sources); {
		case n < atLeast:
			l.addf("sources", "%s needs at least %d sources", rule.Type, atLeast)
		case atMost > 0 && n > atMost:
			l.addf("sources", "%s takes at most %d sources", rule.Type, atMost)
		}
	}
	switch rule.Type {
	case RuleTypeEqual:
		sources(2, 0)
	case RuleTypeOracle:
		sources(1, 1)
		if rule.Field == "" {
			l.addf("field", "field is required")
		}
		switch {
		case len(rule.Expect) == 0, len(rule.Expect) == 1 && (rule.Expect[0] == "equal" || rule.Expect[0] == "contains"):
		default:
			l.addf("expect", "expect is equal or contains")
		}
	case RuleTypeCount:
		if len(rule.Select) == 0 {
			l.addf("select", "select is required")
		}
		if rule.Count == nil && rule.Min == nil && rule.Max == nil && rule.Declared == nil {
			l.addf("", "count rule needs one of count, min, max, declared")
		}
		if rule.Min != nil && rule.Max != nil && *rule.Min > *rule.Max {
			l.addf("min", "min is above max")
		}
		if rule.Declared != nil {
			lintValueSource(rule.Declared, l)
		}
		switch {
		case len(rule.Expect) == 0, len(rule.Expect) == 1 && (rule.Expect[0] == "equal" || rule.Expect[0] == "at-most"):
		default:
			l.addf("expect", "expect is equal or at-most")
		}
	case RuleTypeText:
		lintText(rule, l)
	case RuleTypeTemplate:
		lintTemplate(rule, l)
	case RuleTypeUnique:
		lintGroupBy(rule, l)
		if len(rule.Sources) != 1 {
			l.addf("sources", "unique takes exactly one source")
		}
	case RuleTypeSize:
		lintSize(rule, l)
	case RuleTypeNesting:
		lintNesting(rule, l)
	case RuleTypeClickDepth:
		lintClickDepth(rule, l)
	case RuleTypeNoscript:
		sources(1, 0)
	case RuleTypeJSONLD:
		lintJSONLD(rule, l)
	case RuleTypeLinkedFrom:
		lintLinkedFrom(rule, l)
	case RuleTypeParity:
		lintParity(rule, l)
	case RuleTypeRendered:
		sources(1, 0)
		switch {
		case len(rule.Expect) == 0, len(rule.Expect) == 1 && (rule.Expect[0] == "same" || rule.Expect[0] == "count"):
		default:
			l.addf("expect", "expect is same or count")
		}
	}
	if slices.Contains(pageFetchingRules, rule.Type) {
		lintPageSample(rule, l)
	}
}

// lintPageSample checks group-by and sample of the rules that fetch pages again
func lintPageSample(rule *Rule, l *linter) {
	if rule.GroupBy != "" {
		if re, err := regexp.Compile(rule.GroupBy); err != nil {
			l.addf("group-by", "regex: %v", err)
		} else {
			rule.groupRe = re
		}
	}
	if rule.Sample < 0 {
		l.addf("sample", "sample must not be negative")
	}
}

func lintNormalize(modes StringList, l *linter) {
	for _, mode := range modes {
		if !slices.Contains(normalizers, mode) {
			l.addf("normalize", "unknown normalize %q, want %s", mode, strings.Join(normalizers, ", "))
		}
	}
}

func lintValueSource(s *Source, l *linter) {
	lintNormalize(s.Normalize, l)
	selector := s.selector()
	switch compiled, ok := compileSelector(selector); {
	case s.Header != "" || s.URL:
		if s.Select != "" {
			l.addf("sources", "%s takes no select", map[bool]string{true: "url", false: "header"}[s.URL])
		}
	case !ok:
		l.addf("sources", "invalid or missing selector %q", selector)
	default:
		s.sel = compiled
	}
	modes := 0
	for _, set := range []bool{s.Attr != "", s.Text, len(s.JSONLD) > 0, s.Header != "", s.URL} {
		if set {
			modes++
		}
	}
	if modes != 1 {
		l.addf("sources", "%q takes exactly one of attr, text, jsonld, header, url", selector)
	}
	if (s.Header != "" || s.URL) && (s.Raw || len(s.InType) > 0) {
		l.addf("sources", "header and url sources take neither raw nor in-type")
	}
	if s.Raw && !s.Text {
		l.addf("sources", "raw is only for text sources")
	}
	if len(s.InType) > 0 && len(s.JSONLD) == 0 {
		l.addf("sources", "in-type is only for jsonld sources")
	}
	if s.Regex != "" {
		re, err := regexp.Compile(s.Regex)
		if err != nil {
			l.addf("sources", "regex: %v", err)
		}
		s.re = re
	}
}

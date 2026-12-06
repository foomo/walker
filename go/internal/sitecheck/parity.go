package sitecheck

import (
	"bytes"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
)

// Variant is a way of requesting a page that differs from the run's own: another
// user agent, other request headers.
type Variant struct {
	Name    string            `yaml:"name"`
	Agent   string            `yaml:"agent"`
	Headers map[string]string `yaml:"headers"`
}

// Header are the request headers of the variant.
func (v Variant) Header() http.Header {
	h := http.Header{}
	if v.Agent != "" {
		h.Set("User-Agent", v.Agent)
	}
	for name, value := range v.Headers {
		h.Set(name, value)
	}
	return h
}

// PageTarget is a page that a parity or rendered rule looks at again.
type PageTarget struct {
	Rule string
	URL  string

	rule *Rule
}

// SelectPages decides which of the pages the rules of a type (parity or
// rendered) fetch again: the ones the rule's when.url matches, per group of
// group-by (the first capture group, one group without it) the first sample in
// sorted order, 0 keeps them all. The result is in the order of the rules, then
// by url.
func (r *Rules) SelectPages(ruleType string, pages []string) []PageTarget {
	sorted := append([]string(nil), pages...)
	sort.Strings(sorted)
	var out []PageTarget
	for i := range r.List {
		rule := &r.List[i]
		if rule.Type != ruleType || !r.active(rule) || rule.When.Kind == KindProbe {
			continue
		}
		counts := map[string]int{}
		for _, page := range sorted {
			if rule.When.urlRe != nil && !rule.When.urlRe.MatchString(page) || rule.When.notURLRe != nil && rule.When.notURLRe.MatchString(page) {
				continue
			}
			group := ""
			if rule.groupRe != nil {
				m := rule.groupRe.FindStringSubmatch(page)
				if m == nil {
					continue
				}
				if len(m) > 1 {
					group = m[1]
				}
			}
			if rule.Sample > 0 && counts[group] >= rule.Sample {
				continue
			}
			counts[group]++
			out = append(out, PageTarget{Rule: rule.ID, URL: page, rule: rule})
		}
	}
	return out
}

// Unavailable is the finding for a rule that cannot run, so it does not pass
// for the wrong reason.
func (t PageTarget) Unavailable(reason string) vo.CheckFinding {
	return t.rule.finding(t.URL, "cannot run: %s", reason)
}

// Variants are the requests of a parity target besides the default one.
func (t PageTarget) Variants() []Variant { return t.rule.Variants }

// VariantResponse is what a variant request answered.
type VariantResponse struct {
	Status int
	Body   []byte
	Err    error
}

// Failed is the finding for a request that did not work.
func (t PageTarget) Failed(what string, err error) vo.CheckFinding {
	return t.rule.finding(t.URL, "%s: request failed: %v", what, err)
}

// CheckParity compares what the variants got to what the default request got:
// the status, and the content once the volatile values the rule strips are gone.
func (t PageTarget) CheckParity(baseline VariantResponse, variants map[string]VariantResponse) []vo.CheckFinding {
	rule := t.rule
	var out []vo.CheckFinding
	want := rule.parityContent(baseline.Body)
	for _, v := range rule.Variants {
		got, ok := variants[v.Name]
		switch {
		case !ok:
		case got.Err != nil:
			out = append(out, t.Failed("variant "+v.Name, got.Err))
		case got.Status != baseline.Status:
			out = append(out, rule.finding(t.URL, "variant %s: status %d, the default request got %d", v.Name, got.Status, baseline.Status))
		default:
			if diff := firstDifference(want, rule.parityContent(got.Body)); diff != "" {
				out = append(out, rule.finding(t.URL, "variant %s: content differs from the default request, %s", v.Name, diff))
			}
		}
	}
	return out
}

// parityContent is what two responses are compared by: the html (compare: html)
// or the text of the page without scripts and styles (compare: text), the strip
// patterns removed, the whitespace collapsed.
func (rule *Rule) parityContent(body []byte) string {
	content := string(body)
	if rule.Compare == "text" {
		if doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body)); err == nil {
			doc.Find("script, style, template").Remove()
			content = doc.Find("html").Text()
		}
	}
	for _, re := range rule.normalizeRe {
		content = re.ReplaceAllString(content, "")
	}
	return betweenTags.ReplaceAllString(collapseSpace(content), "><")
}

// betweenTags is white space that html ignores
var betweenTags = regexp.MustCompile(`>\s+<`)

func firstDifference(a, b string) string {
	if a == b {
		return ""
	}
	ra, rb := []rune(a), []rune(b)
	i := 0
	for i < len(ra) && i < len(rb) && ra[i] == rb[i] {
		i++
	}
	around := func(r []rune) string {
		from, to := max(i-20, 0), min(i+40, len(r))
		return "…" + string(r[from:to]) + "…"
	}
	return fmt.Sprintf("at character %d: %q against %q", i, around(ra), around(rb))
}

func lintParity(rule *Rule, add func(string, string, ...any)) {
	if len(rule.Variants) == 0 {
		add("variants", "variants is required, the requests to compare with the default one")
	}
	names := map[string]bool{}
	for _, v := range rule.Variants {
		switch {
		case v.Name == "":
			add("variants", "a variant needs a name")
		case names[v.Name]:
			add("variants", "duplicate variant %q", v.Name)
		case v.Agent == "" && len(v.Headers) == 0:
			add("variants", "variant %q needs an agent or headers", v.Name)
		}
		names[v.Name] = true
	}
	switch rule.Compare {
	case "", "html", "text":
	default:
		add("compare", "unknown compare %q, want html or text", rule.Compare)
	}
	for _, pattern := range rule.Strip {
		re, err := regexp.Compile(pattern)
		if err != nil {
			add("strip", "regex: %v", err)
			continue
		}
		rule.normalizeRe = append(rule.normalizeRe, re)
	}
}

// NeedsRenderer reports whether an active rule compares the raw html with the
// rendered page or reads the console of the page, which takes a browser.
func (r *Rules) NeedsRenderer() bool {
	for i := range r.List {
		if (r.List[i].Type == "rendered" || r.List[i].Type == "console") && r.active(&r.List[i]) {
			return true
		}
	}
	return false
}

// CheckRendered compares the values of the rule's sources in the raw html of the
// page with those in its html after the scripts ran. Both have to hold the same
// values (the same number of them with expect: count): a value the rendered
// page has and the raw html lacks only exists after rendering, one the raw html
// has and the rendered page lacks is replaced by the client.
func (t PageTarget) CheckRendered(raw, rendered *goquery.Document) []vo.CheckFinding {
	rule := t.rule
	var out []vo.CheckFinding
	for _, s := range rule.Sources {
		rawValues := sortedValues(normalizeAll(s.values(raw, true), rule.modes(s)))
		renderedValues := sortedValues(normalizeAll(s.values(rendered, true), rule.modes(s)))
		if len(rule.Expect) == 1 && rule.Expect[0] == "count" {
			if len(rawValues) != len(renderedValues) {
				out = append(out, rule.finding(t.URL, "%s: %d in the raw html, %d after rendering", s.describe(), len(rawValues), len(renderedValues)))
			}
			continue
		}
		if only := multisetMinus(renderedValues, rawValues); len(only) > 0 {
			out = append(out, rule.finding(t.URL, "%s: only exists after rendering: %s", s.describe(), listValues(only)))
		}
		if only := multisetMinus(rawValues, renderedValues); len(only) > 0 {
			out = append(out, rule.finding(t.URL, "%s: in the raw html but not after rendering: %s", s.describe(), listValues(only)))
		}
	}
	return out
}

func sortedValues(values []string) []string {
	sort.Strings(values)
	return values
}

// multisetMinus are the values of a, with their multiplicity, that b does not have
func multisetMinus(a, b []string) []string {
	have := map[string]int{}
	for _, v := range b {
		have[v]++
	}
	var out []string
	for _, v := range a {
		if have[v] > 0 {
			have[v]--
			continue
		}
		out = append(out, v)
	}
	return out
}

func listValues(values []string) string {
	const shown = 5
	var parts []string
	for i, v := range values {
		if i == shown {
			parts = append(parts, fmt.Sprintf("and %d more", len(values)-shown))
			break
		}
		parts = append(parts, fmt.Sprintf("%q", shorten(v)))
	}
	return strings.Join(parts, ", ")
}

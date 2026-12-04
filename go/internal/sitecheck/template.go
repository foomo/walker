package sitecheck

import (
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
)

// Slot is a value a template is filled with. It reads as empty when the value
// of the slot named by OmitIfIn already contains it, ignoring case and umlaut
// spellings.
type Slot struct {
	Source   `yaml:",inline"`
	OmitIfIn string `yaml:"omit-if-in"`
}

type templateNode struct {
	literal string
	slot    string
	group   []templateNode
	isGroup bool
}

// templateItem is a literal or a slot filled with its value, once the groups
// are resolved
type templateItem struct {
	literal string
	slot    string
	value   string
}

func parseTemplate(s string) ([]templateNode, error) {
	var (
		top     []templateNode
		group   []templateNode
		inGroup bool
		lit     strings.Builder
	)
	cur := func() *[]templateNode {
		if inGroup {
			return &group
		}
		return &top
	}
	flush := func() {
		if lit.Len() > 0 {
			*cur() = append(*cur(), templateNode{literal: lit.String()})
			lit.Reset()
		}
	}
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		switch r := runes[i]; r {
		case '\\':
			i++
			if i >= len(runes) || !strings.ContainsRune(`[]{}\`, runes[i]) {
				return nil, fmt.Errorf("unknown escape in %q", s)
			}
			lit.WriteRune(runes[i])
		case '{':
			end := slices.Index(runes[i:], '}')
			if end < 0 {
				return nil, fmt.Errorf("unterminated slot in %q", s)
			}
			name := strings.TrimSpace(string(runes[i+1 : i+end]))
			if name == "" {
				return nil, fmt.Errorf("empty slot in %q", s)
			}
			flush()
			*cur() = append(*cur(), templateNode{slot: name})
			i += end
		case '[':
			if inGroup {
				return nil, fmt.Errorf("groups do not nest in %q", s)
			}
			flush()
			inGroup = true
		case ']':
			if !inGroup {
				return nil, fmt.Errorf("unexpected ] in %q", s)
			}
			flush()
			top = append(top, templateNode{isGroup: true, group: group})
			group, inGroup = nil, false
		case '}':
			return nil, fmt.Errorf("unexpected } in %q", s)
		default:
			lit.WriteRune(r)
		}
	}
	if inGroup {
		return nil, fmt.Errorf("unterminated group in %q", s)
	}
	flush()
	return top, nil
}

func (n templateNode) slots() []string {
	switch {
	case n.isGroup:
		var out []string
		for _, c := range n.group {
			out = append(out, c.slots()...)
		}
		return out
	case n.slot != "":
		return []string{n.slot}
	}
	return nil
}

func (rule *Rule) slotValues(doc *goquery.Document) map[string]string {
	raw := map[string]string{}
	for name, slot := range rule.Slots {
		if values := slot.Source.values(doc, true); len(values) > 0 {
			raw[name] = normalize(values[0].raw, rule.modes(slot.Source))
		}
	}
	out := map[string]string{}
	for name, value := range raw {
		other := rule.Slots[name].OmitIfIn
		if other != "" && value != "" && strings.Contains(fold(raw[other]), fold(value)) {
			continue
		}
		out[name] = value
	}
	return out
}

// compose fills the template from the page: groups with an empty slot drop out,
// an empty slot outside a group is an error.
func (rule *Rule) compose(doc *goquery.Document) (items []templateItem, text string, err error) {
	values := rule.slotValues(doc)
	modes := rule.modes(*rule.Actual)
	var b strings.Builder
	var emit func(nodes []templateNode) error
	emit = func(nodes []templateNode) error {
		for _, n := range nodes {
			switch {
			case n.isGroup:
				if slices.ContainsFunc(n.slots(), func(s string) bool { return values[s] == "" }) {
					continue
				}
				if err := emit(n.group); err != nil {
					return err
				}
			case n.slot != "":
				if values[n.slot] == "" {
					return fmt.Errorf("no value for slot %s", n.slot)
				}
				items = append(items, templateItem{slot: n.slot, value: values[n.slot]})
				b.WriteString(values[n.slot])
			default:
				literal := foldLiteral(n.literal, modes)
				items = append(items, templateItem{literal: literal})
				b.WriteString(literal)
			}
		}
		return nil
	}
	if err := emit(rule.nodes); err != nil {
		return nil, "", err
	}
	return items, b.String(), nil
}

// foldLiteral applies the modes that change letters to a literal of the
// template, without collapsing the spaces around it
func foldLiteral(s string, modes StringList) string {
	for _, mode := range modes {
		switch mode {
		case "lower":
			s = strings.ToLower(s)
		case "fold":
			s = fold(s)
		}
	}
	return s
}

func (rule *Rule) checkTemplate(doc *goquery.Document, pageURL *url.URL) ([]vo.CheckFinding, bool) {
	page := pageURL.String()
	values := rule.Actual.values(doc, true)
	if len(values) == 0 {
		if rule.Optional {
			return nil, false
		}
		return []vo.CheckFinding{rule.finding(page, "%s: no value found", rule.Actual.describe())}, true
	}
	actual := normalize(values[0].raw, rule.modes(*rule.Actual))
	items, composed, err := rule.compose(doc)
	if err != nil {
		return []vo.CheckFinding{rule.finding(page, "%s: %v", rule.Actual.describe(), err)}, true
	}
	what := rule.Actual.describe()
	var out []vo.CheckFinding
	if rule.Shorten != "" && utf8.RuneCountInString(composed) > *rule.MaxLength {
		if ok, why := rule.acceptable(items, composed, actual); !ok {
			out = append(out, rule.finding(page, "%s is %q: %s", what, shorten(actual), why))
		}
		return out, true
	}
	if actual != composed {
		out = append(out, rule.finding(page, "%s is %q, the template gives %q", what, shorten(actual), shorten(composed)))
	}
	if n := utf8.RuneCountInString(actual); rule.MaxLength != nil && n > *rule.MaxLength {
		out = append(out, rule.finding(page, "%s is %d characters, at most %d", what, n, *rule.MaxLength))
	}
	return out, true
}

// acceptable judges a value for a composition that is over max-length: it has
// to be the composition shortened the way the rule says, and no more than that.
func (rule *Rule) acceptable(items []templateItem, composed, actual string) (bool, string) {
	max := *rule.MaxLength
	if rule.Shorten == "segments" {
		return rule.acceptableSegments(composed, actual, max)
	}
	if utf8.RuneCountInString(actual) > max {
		return false, fmt.Sprintf("%d characters, at most %d", utf8.RuneCountInString(actual), max)
	}
	if rule.matchesShortened(items, actual, max) {
		return true, ""
	}
	return false, fmt.Sprintf("not the template %q with its slots shortened at word boundaries to fit %d characters, as tightly as possible", composed, max)
}

func (rule *Rule) acceptableSegments(composed, actual string, max int) (bool, string) {
	segments := strings.Split(composed, rule.Separator)
	keep := 1
	if rule.KeepSegments != nil {
		keep = *rule.KeepSegments
	}
	for k := len(segments); k >= keep; k-- {
		expected := strings.TrimSpace(strings.Join(segments[:k], rule.Separator))
		if utf8.RuneCountInString(expected) > max {
			continue
		}
		if actual == expected {
			return true, ""
		}
		if k < len(segments) && strings.HasSuffix(composed, ".") && !strings.HasSuffix(expected, ".") &&
			actual == expected+"." && utf8.RuneCountInString(actual) <= max {
			return true, ""
		}
		return false, fmt.Sprintf("want the first %d segments, %q", k, expected)
	}
	return false, fmt.Sprintf("the first %d segments can not fit %d characters", keep, max)
}

func (rule *Rule) shortenable(slot string) bool {
	return len(rule.ShortenSlots) == 0 || rule.ShortenSlots.contains(slot)
}

// wordPrefixes are the prefixes of value that end before a space, longest first
func wordPrefixes(value string) []string {
	var out []string
	for i := len(value) - 1; i > 0; i-- {
		if value[i] == ' ' {
			if prefix := strings.TrimSpace(value[:i]); prefix != "" {
				out = append(out, prefix)
			}
		}
	}
	return out
}

// matchesShortened says whether actual is items with some slots cut to a word
// prefix, at most max characters long, and tight: the next word of the last cut
// slot would not have fit.
func (rule *Rule) matchesShortened(items []templateItem, actual string, max int) bool {
	type cut struct{ used, full string }
	var walk func(i int, rest string, cuts []cut) bool
	walk = func(i int, rest string, cuts []cut) bool {
		if i == len(items) {
			if rest != "" || len(cuts) == 0 {
				return false
			}
			last := cuts[len(cuts)-1]
			next := last.full
			if prefixes := wordPrefixes(last.full); len(prefixes) > 0 {
				for j := len(prefixes) - 1; j >= 0; j-- {
					if utf8.RuneCountInString(prefixes[j]) > utf8.RuneCountInString(last.used) {
						next = prefixes[j]
						break
					}
				}
			}
			return utf8.RuneCountInString(actual)+utf8.RuneCountInString(next)-utf8.RuneCountInString(last.used) > max
		}
		item := items[i]
		if item.slot == "" {
			return strings.HasPrefix(rest, item.literal) && walk(i+1, rest[len(item.literal):], cuts)
		}
		if strings.HasPrefix(rest, item.value) && walk(i+1, rest[len(item.value):], cuts) {
			return true
		}
		if !rule.shortenable(item.slot) {
			return false
		}
		for _, prefix := range wordPrefixes(item.value) {
			if strings.HasPrefix(rest, prefix) && walk(i+1, rest[len(prefix):], append(cuts[:len(cuts):len(cuts)], cut{prefix, item.value})) {
				return true
			}
		}
		return false
	}
	return walk(0, actual, nil)
}

func lintTemplate(rule *Rule, add func(string, string, ...any)) {
	if len(rule.Sources) > 0 {
		add("sources", "template takes actual and slots, not sources")
	}
	if rule.Actual == nil {
		add("", "actual is required")
	} else {
		lintValueSource(rule.Actual, add)
	}
	names := make([]string, 0, len(rule.Slots))
	for name := range rule.Slots {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		slot := rule.Slots[name]
		lintValueSource(&slot.Source, add)
		rule.Slots[name] = slot
		if slot.OmitIfIn != "" {
			if _, ok := rule.Slots[slot.OmitIfIn]; !ok {
				add("slots", "omit-if-in names the unknown slot %q", slot.OmitIfIn)
			}
		}
	}
	switch rule.Shorten {
	case "":
		if len(rule.ShortenSlots) > 0 || rule.Separator != "" || rule.KeepSegments != nil {
			add("shorten", "shorten-slots, separator and keep-segments need shorten")
		}
	case "words", "segments":
		if rule.MaxLength == nil {
			add("shorten", "shorten needs max-length")
		}
		if rule.Shorten == "segments" && rule.Separator == "" {
			add("separator", "segments needs a separator")
		}
		if rule.KeepSegments != nil && *rule.KeepSegments < 1 {
			add("keep-segments", "keep-segments is at least 1")
		}
	default:
		add("shorten", "shorten is words or segments")
	}
	for _, name := range rule.ShortenSlots {
		if _, ok := rule.Slots[name]; !ok {
			add("shorten-slots", "shorten-slots names the unknown slot %q", name)
		}
	}
	if strings.TrimSpace(rule.Template) == "" {
		add("", "template is required")
		return
	}
	nodes, err := parseTemplate(rule.Template)
	if err != nil {
		add("template", "%v", err)
		return
	}
	rule.nodes = nodes
	for _, n := range nodes {
		for _, s := range n.slots() {
			if _, ok := rule.Slots[s]; !ok {
				add("template", "unknown slot %q", s)
			}
		}
	}
}

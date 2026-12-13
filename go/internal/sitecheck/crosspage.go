package sitecheck

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
)

// CollectCrossPage reads what the page contributes to the cross-page rules: for
// every rule whose group-by matches the path of target, the entity (capture 1)
// and the sorted distinct values of attr of the selected elements. Elements
// without the attribute are left out.
func (r *Rules) CollectCrossPage(doc *goquery.Document, target *url.URL) []vo.CrossPageValue {
	var out []vo.CrossPageValue
	for rule := range r.rules(RuleTypeCrossPage, RuleTypeUnique) {
		if !rule.appliesTo(doc, target) {
			continue
		}
		m := rule.groupRe.FindStringSubmatch(target.Path)
		if m == nil {
			continue
		}
		if rule.Type == RuleTypeUnique {
			var values []string
			for _, v := range rule.sourceValues(doc, rule.Sources[0]) {
				if v != "" {
					values = append(values, v)
				}
			}
			if len(values) > 0 {
				out = append(out, vo.CrossPageValue{Rule: rule.ID, Entity: strings.Join(m[1:], "/"), Values: values})
			}
			continue
		}
		found := rule.crossPageValues(doc)
		out = append(out, vo.CrossPageValue{Rule: rule.ID, Entity: m[1], Values: found})
	}
	return out
}

// crossPageValues are the sorted distinct values of a cross-page rule on a
// page: the attribute of the selected elements, their text, or one hash of it
func (rule *Rule) crossPageValues(doc *goquery.Document) []string {
	found := map[string]bool{}
	strip := func(value string) string {
		for _, re := range rule.stripRe {
			value = re.ReplaceAllString(value, "")
		}
		return value
	}
	var texts []string
	for _, sel := range rule.selectors {
		doc.FindMatcher(sel).Each(func(_ int, s *goquery.Selection) {
			switch {
			case rule.Attr != "":
				if value, ok := s.Attr(rule.Attr); ok {
					value = strip(value)
					if len(rule.Normalize) > 0 {
						value = normalize(value, rule.Normalize)
					}
					found[value] = true
				}
			default:
				texts = append(texts, visibleText(s))
			}
		})
	}
	if rule.Fingerprint != "" && len(texts) > 0 {
		sum := sha256.Sum256([]byte(normalize(strip(strings.Join(texts, " ")), rule.Normalize)))
		found[hex.EncodeToString(sum[:8])] = true
	} else if rule.Fingerprint == "" {
		for _, text := range texts {
			if value := normalize(strip(text), rule.Normalize); value != "" {
				found[value] = true
			}
		}
	}
	return sortedSet(found)
}

// visibleText is the text of an element without what scripts, styles and
// templates hold, whitespace collapsed
func visibleText(s *goquery.Selection) string {
	c := s.Clone()
	c.Find("script, style, noscript, template").Remove()
	return collapseSpace(c.Text())
}

// valueLabel names what a cross-page rule compares, for its findings
func (rule *Rule) valueLabel() string {
	switch {
	case rule.Fingerprint != "":
		return "fingerprint of the text"
	case rule.Text:
		return "text"
	}
	return rule.Attr
}

// PageValues are the cross-page values of one page.
type PageValues struct {
	Page   string
	Values []vo.CrossPageValue
}

// CheckCrossPage compares the pages of each group: the pages that belong to the
// same entity have to have the same values. Groups of one page are not looked
// at. The outcome is by page; a page whose values differ from the most common
// ones - on a tie from the first page in sorted order - gets a finding that
// names the entity, the pages it differs from and the values.
func (r *Rules) CheckCrossPage(pages []PageValues) map[string]Outcome {
	type member struct {
		page   string
		values []string
	}
	pages = slices.Clone(pages)
	slices.SortStableFunc(pages, func(a, b PageValues) int { return cmp.Compare(a.Page, b.Page) })
	out := outcomes{}
	for rule := range r.rules(RuleTypeCrossPage, RuleTypeUnique) {
		if rule.Type == RuleTypeUnique {
			rule.checkUnique(pages, out)
			continue
		}
		groups := map[string][]member{}
		var entities []string
		for _, p := range pages {
			for _, v := range p.Values {
				if v.Rule != rule.ID {
					continue
				}
				if _, ok := groups[v.Entity]; !ok {
					entities = append(entities, v.Entity)
				}
				groups[v.Entity] = append(groups[v.Entity], member{p.Page, v.Values})
			}
		}
		for _, entity := range entities {
			members := groups[entity]
			if len(members) < 2 {
				continue
			}
			byCount := rule.Compare == "count"
			key := func(values []string) string {
				if byCount {
					return strconv.Itoa(len(values))
				}
				return strings.Join(values, "\x00")
			}
			counts := map[string]int{}
			for _, m := range members {
				counts[key(m.values)]++
			}
			reference := members[0]
			for _, m := range members {
				if counts[key(m.values)] > counts[key(reference.values)] {
					reference = m
				}
			}
			var same []string
			for _, m := range members {
				if key(m.values) == key(reference.values) {
					same = append(same, m.page)
				}
			}
			for _, m := range members {
				out.ran(m.page, rule.ID)
				switch {
				case key(m.values) == key(reference.values):
				case byCount:
					out.fail(m.page, rule.finding(m.page,
						"%s: %d values of %s, %d on %s", entity, len(m.values), strings.Join(rule.Select, ", "), len(reference.values), strings.Join(same, ", ")))
				default:
					out.fail(m.page, rule.finding(m.page,
						"%s: %s of %s differs from %s: extra [%s], missing [%s]", entity, rule.valueLabel(), strings.Join(rule.Select, ", "),
						strings.Join(same, ", "), strings.Join(difference(m.values, reference.values), ", "), strings.Join(difference(reference.values, m.values), ", ")))
				}
			}
		}
	}
	return out
}

// difference are the values of a that are not in b
func difference(a, b []string) []string {
	var out []string
	for _, v := range a {
		if !slices.Contains(b, v) {
			out = append(out, v)
		}
	}
	return out
}

type uniqueMember struct {
	page, entity string
	values       []string
}

// checkUnique finds a value that two pages of one group have; every page that
// contributed to the rule ran it, a page alone in its group included.
func (rule *Rule) checkUnique(pages []PageValues, out outcomes) {
	type holders map[string][]string
	byEntity := map[string]holders{}
	var members []uniqueMember
	for _, p := range pages {
		for _, v := range p.Values {
			if v.Rule != rule.ID {
				continue
			}
			if byEntity[v.Entity] == nil {
				byEntity[v.Entity] = holders{}
			}
			for _, value := range v.Values {
				byEntity[v.Entity][value] = append(byEntity[v.Entity][value], p.Page)
			}
			members = append(members, uniqueMember{p.Page, v.Entity, v.Values})
		}
	}
	for _, m := range members {
		out.ran(m.page, rule.ID)
		for _, value := range m.values {
			var others []string
			for _, page := range byEntity[m.entity][value] {
				if page != m.page {
					others = append(others, page)
				}
			}
			if len(others) == 0 {
				continue
			}
			list := strings.Join(others[:min(len(others), 5)], ", ")
			if len(others) > 5 {
				list += fmt.Sprintf(" and %d more", len(others)-5)
			}
			out.fail(m.page, rule.finding(m.page, "%q is also on %s", shorten(value), list))
		}
	}
}

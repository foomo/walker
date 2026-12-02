package sitecheck

import (
	"net/url"
	"slices"
	"sort"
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
	for i := range r.List {
		rule := &r.List[i]
		if rule.Type != "cross-page" || !r.active(rule) {
			continue
		}
		m := rule.groupRe.FindStringSubmatch(target.Path)
		if m == nil {
			continue
		}
		found := map[string]bool{}
		for _, selector := range rule.Select {
			doc.Find(selector).Each(func(_ int, s *goquery.Selection) {
				if value, ok := s.Attr(rule.Attr); ok {
					found[value] = true
				}
			})
		}
		values := make([]string, 0, len(found))
		for v := range found {
			values = append(values, v)
		}
		sort.Strings(values)
		out = append(out, vo.CrossPageValue{Rule: rule.ID, Entity: m[1], Values: values})
	}
	return out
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
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].Page < pages[j].Page })
	out := map[string]Outcome{}
	for i := range r.List {
		rule := &r.List[i]
		if rule.Type != "cross-page" || !r.active(rule) {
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
			counts := map[string]int{}
			for _, m := range members {
				counts[strings.Join(m.values, "\x00")]++
			}
			reference := members[0]
			for _, m := range members {
				if counts[strings.Join(m.values, "\x00")] > counts[strings.Join(reference.values, "\x00")] {
					reference = m
				}
			}
			var same []string
			for _, m := range members {
				if slices.Equal(m.values, reference.values) {
					same = append(same, m.page)
				}
			}
			for _, m := range members {
				outcome := out[m.page]
				outcome.Ran = append(outcome.Ran, rule.ID)
				if !slices.Equal(m.values, reference.values) {
					outcome.Findings = append(outcome.Findings, rule.finding(m.page,
						"%s: %s of %s differs from %s: extra [%s], missing [%s]", entity, rule.Attr, strings.Join(rule.Select, ", "),
						strings.Join(same, ", "), strings.Join(difference(m.values, reference.values), ", "), strings.Join(difference(reference.values, m.values), ", ")))
				}
				out[m.page] = outcome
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

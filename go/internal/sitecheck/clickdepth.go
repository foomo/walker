package sitecheck

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

func lintClickDepth(rule *Rule, l *linter) {
	switch {
	case rule.Max == nil:
		l.addf("max", "max is required")
	case *rule.Max < 0:
		l.addf("max", "max must not be negative")
	}
	if rule.From != "" {
		l.addf("from", "from is not for click-depth rules")
	}
	if len(rule.Ignore) > 0 {
		l.addf("ignore", "ignore is not for click-depth rules")
	}
	if rule.Match != "" {
		re, err := regexp.Compile(rule.Match)
		if err != nil {
			l.addf("match", "regex: %v", err)
			return
		}
		rule.matchRe = re
	}
}

// CheckClickDepth measures, over the pages of a run, the fewest clicks along
// the links each click-depth rule selected from a start page to every page the
// rule judges. Links to urls that are not pages of the run do not extend a
// path. The findings are by page.
func (r *Rules) CheckClickDepth(pages []PageLinks, starts []string) map[string]Outcome {
	pages = slices.Clone(pages)
	slices.SortStableFunc(pages, func(a, b PageLinks) int { return cmp.Compare(a.Page, b.Page) })
	out := outcomes{}
	if len(pages) == 0 {
		return out
	}
	for rule := range r.rules(RuleTypeClickDepth) {
		if len(starts) == 0 {
			out.fail(pages[0].Page, rule.finding(pages[0].Page, "click-depth needs a crawl (validator crawl, check.Crawl): without start pages there is nothing to count from"))
			continue
		}
		depth := rule.clickDepths(pages, starts)
		what := "a[href]"
		if len(rule.Select) > 0 {
			what = strings.Join(rule.Select, ", ")
		}
		for _, p := range pages {
			if rule.matchRe != nil && !rule.matchRe.MatchString(p.Page) {
				continue
			}
			out.ran(p.Page, rule.ID)
			switch d, ok := depth[urlKeyOf(p.Page)]; {
			case !ok:
				out.fail(p.Page, rule.finding(p.Page, "not reachable from the start pages by %s", what))
			case d > *rule.Max:
				out.fail(p.Page, rule.finding(p.Page, "%d clicks from the start, at most %d", d, *rule.Max))
			}
		}
	}
	return out
}

func (rule *Rule) clickDepths(pages []PageLinks, starts []string) map[string]int {
	links := map[string][]string{}
	for _, p := range pages {
		key := urlKeyOf(p.Page)
		for _, s := range p.Sets {
			if s.Rule != rule.ID {
				continue
			}
			for _, l := range s.URLs {
				links[key] = append(links[key], urlKeyOf(l))
			}
		}
	}
	inRun := map[string]bool{}
	for _, p := range pages {
		inRun[urlKeyOf(p.Page)] = true
	}
	depth := map[string]int{}
	var queue []string
	for _, s := range starts {
		if key := urlKeyOf(s); inRun[key] {
			if _, seen := depth[key]; !seen {
				depth[key] = 0
				queue = append(queue, key)
			}
		}
	}
	for len(queue) > 0 {
		page := queue[0]
		queue = queue[1:]
		for _, next := range links[page] {
			if _, seen := depth[next]; !seen && inRun[next] {
				depth[next] = depth[page] + 1
				queue = append(queue, next)
			}
		}
	}
	return depth
}

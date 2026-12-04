package sitecheck

import (
	"net/url"
	"regexp"
	"sort"
	"strings"
)

func lintClickDepth(rule *Rule, add func(string, string, ...any)) {
	switch {
	case rule.Max == nil:
		add("max", "max is required")
	case *rule.Max < 0:
		add("max", "max must not be negative")
	}
	if rule.From != "" {
		add("from", "from is not for click-depth rules")
	}
	if len(rule.Ignore) > 0 {
		add("ignore", "ignore is not for click-depth rules")
	}
	if rule.Match != "" {
		re, err := regexp.Compile(rule.Match)
		if err != nil {
			add("match", "regex: %v", err)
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
	pages = append([]PageLinks(nil), pages...)
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].Page < pages[j].Page })
	out := map[string]Outcome{}
	if len(pages) == 0 {
		return out
	}
	for i := range r.List {
		rule := &r.List[i]
		if rule.Type != "click-depth" || !r.active(rule) {
			continue
		}
		if len(starts) == 0 {
			o := out[pages[0].Page]
			o.Ran = append(o.Ran, rule.ID)
			o.Findings = append(o.Findings, rule.finding(pages[0].Page, "click-depth needs a crawl (validator crawl, check.Crawl): without start pages there is nothing to count from"))
			out[pages[0].Page] = o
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
			o := out[p.Page]
			o.Ran = append(o.Ran, rule.ID)
			switch d, ok := depth[pageKey(p.Page)]; {
			case !ok:
				o.Findings = append(o.Findings, rule.finding(p.Page, "not reachable from the start pages by %s", what))
			case d > *rule.Max:
				o.Findings = append(o.Findings, rule.finding(p.Page, "%d clicks from the start, at most %d", d, *rule.Max))
			}
			out[p.Page] = o
		}
	}
	return out
}

func pageKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return urlKey(u)
}

func (rule *Rule) clickDepths(pages []PageLinks, starts []string) map[string]int {
	links := map[string][]string{}
	for _, p := range pages {
		key := pageKey(p.Page)
		for _, s := range p.Sets {
			if s.Rule != rule.ID {
				continue
			}
			for _, l := range s.URLs {
				links[key] = append(links[key], pageKey(l))
			}
		}
	}
	inRun := map[string]bool{}
	for _, p := range pages {
		inRun[pageKey(p.Page)] = true
	}
	depth := map[string]int{}
	var queue []string
	for _, s := range starts {
		if key := pageKey(s); inRun[key] {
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

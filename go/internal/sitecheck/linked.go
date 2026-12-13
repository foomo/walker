package sitecheck

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/andybalholm/cascadia"
	"github.com/foomo/walker/go/internal/vo"
)

// CollectLinkSets lists, for every linked-from rule, the urls the page links to
// with the selected elements (a[href] without select), resolved against the page,
// distinct and sorted. <noscript> is text in the parsed page, so a link that is
// only in it is not a link here, as for a crawler that reads the raw html.
func (r *Rules) CollectLinkSets(doc *goquery.Document, pageURL *url.URL) []vo.LinkSet {
	var out []vo.LinkSet
	for rule := range r.rules(RuleTypeLinkedFrom, RuleTypeClickDepth) {
		selectors := rule.selectors
		if len(rule.Select) == 0 {
			selectors = []cascadia.Selector{anchorSelector}
		}
		found := map[string]bool{}
		for _, sel := range selectors {
			doc.FindMatcher(sel).Each(func(_ int, s *goquery.Selection) {
				if href, ok := s.Attr("href"); ok {
					if u := resolveSubresource(pageURL, href); u != "" {
						found[u] = true
					}
				}
			})
		}
		out = append(out, vo.LinkSet{Rule: rule.ID, URLs: sortedSet(found)})
	}
	return out
}

// PageLinks are the link sets of one page.
type PageLinks struct {
	Page string
	Sets []vo.LinkSet
}

// CheckLinkedFrom judges the pages that a linked-from rule's match selects: each
// has to be linked from the page that from names, the match expanded into it
// ($1 is the first capture group of match), or from any other page of the run
// without from. A parent that is not among the pages cannot be judged and is a
// finding. The findings are by page.
func (r *Rules) CheckLinkedFrom(pages []PageLinks) map[string]Outcome {
	out := outcomes{}
	for rule := range r.rules(RuleTypeLinkedFrom) {
		links := map[string]map[string]bool{}
		for _, p := range pages {
			u, err := url.Parse(p.Page)
			if err != nil {
				continue
			}
			set := links[urlKey(u)]
			if set == nil {
				set = map[string]bool{}
				links[urlKey(u)] = set
			}
			for _, s := range p.Sets {
				if s.Rule != rule.ID {
					continue
				}
				for _, l := range s.URLs {
					if lu, err := url.Parse(l); err == nil {
						set[urlKey(lu)] = true
					}
				}
			}
		}
		if rule.URLsFile != "" {
			rule.checkListed(links, pages, out)
			continue
		}
		for _, p := range pages {
			m := rule.matchRe.FindStringSubmatchIndex(p.Page)
			if m == nil {
				continue
			}
			u, err := url.Parse(p.Page)
			if err != nil {
				continue
			}
			out.ran(p.Page, rule.ID)
			target := urlKey(u)
			if rule.From == "" {
				if !linkedFromAny(links, target) {
					out.fail(p.Page, rule.finding(p.Page, "no other page of the run links to it"))
				}
				continue
			}
			parent := string(rule.matchRe.ExpandString(nil, rule.From, p.Page, m))
			var set map[string]bool
			known := false
			if pu, err := url.Parse(parent); err == nil {
				set, known = links[urlKey(pu)]
			}
			switch {
			case !known:
				out.fail(p.Page, rule.finding(p.Page, "its parent %s is not part of the run, the link cannot be checked", parent))
			case !set[target]:
				out.fail(p.Page, rule.finding(p.Page, "not linked from %s", parent))
			}
		}
	}
	return out
}

// checkListed judges the urls of the rule's list: each has to be linked from a
// page of the run. There is no page to attach a missing url to, so the findings
// go to the first page in sorted order, and relative entries join its host.
func (rule *Rule) checkListed(links map[string]map[string]bool, pages []PageLinks, out outcomes) {
	if len(pages) == 0 {
		return
	}
	first := pages[0].Page
	for _, p := range pages {
		if p.Page < first {
			first = p.Page
		}
	}
	out.ran(first, rule.ID)
	if rule.list == nil {
		out.fail(first, rule.finding(first, "urls-file %s: the list was not loaded, load the rule file with LoadFile", rule.URLsFile))
		return
	}
	base, err := url.Parse(first)
	if err != nil {
		return
	}
	for _, target := range rule.list.urls(base) {
		if !linkedFromAny(links, urlKey(target)) {
			out.fail(first, rule.finding(first, "listed url %s is not linked from any page", target.String()))
		}
	}
}

// linkedFromAny says whether a page other than the target links to it
func linkedFromAny(links map[string]map[string]bool, target string) bool {
	for page, set := range links {
		if page != target && set[target] {
			return true
		}
	}
	return false
}

func lintLinkedFrom(rule *Rule, l *linter) {
	if rule.URLsFile != "" {
		if rule.Match != "" || rule.From != "" {
			l.addf("urls-file", "urls-file is exclusive with match and from")
		}
		return
	}
	if rule.Match == "" {
		l.addf("match", "match is required, the regex of the urls that have to be linked (or urls-file, the file that lists them)")
		return
	}
	re, err := regexp.Compile(rule.Match)
	if err != nil {
		l.addf("match", "regex: %v", err)
		return
	}
	rule.matchRe = re
	if re.NumSubexp() == 0 && strings.Contains(rule.From, "$") {
		l.addf("from", "from refers to a capture group, match has none")
	}
}

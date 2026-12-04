package sitecheck

import (
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
)

// CollectLinkSets lists, for every linked-from rule, the urls the page links to
// with the selected elements (a[href] without select), resolved against the page,
// distinct and sorted. <noscript> is text in the parsed page, so a link that is
// only in it is not a link here, as for a crawler that reads the raw html.
func (r *Rules) CollectLinkSets(doc *goquery.Document, pageURL *url.URL) []vo.LinkSet {
	var out []vo.LinkSet
	for i := range r.List {
		rule := &r.List[i]
		if rule.Type != "linked-from" || !r.active(rule) {
			continue
		}
		selectors := rule.Select
		if len(selectors) == 0 {
			selectors = StringList{"a[href]"}
		}
		found := map[string]bool{}
		for _, selector := range selectors {
			doc.Find(selector).Each(func(_ int, s *goquery.Selection) {
				if href, ok := s.Attr("href"); ok {
					if u := resolveSubresource(pageURL, href); u != "" {
						found[u] = true
					}
				}
			})
		}
		urls := make([]string, 0, len(found))
		for u := range found {
			urls = append(urls, u)
		}
		sort.Strings(urls)
		out = append(out, vo.LinkSet{Rule: rule.ID, URLs: urls})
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
	out := map[string]Outcome{}
	for i := range r.List {
		rule := &r.List[i]
		if rule.Type != "linked-from" || !r.active(rule) {
			continue
		}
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
		for _, p := range pages {
			m := rule.matchRe.FindStringSubmatchIndex(p.Page)
			if m == nil {
				continue
			}
			u, err := url.Parse(p.Page)
			if err != nil {
				continue
			}
			o := out[p.Page]
			o.Ran = append(o.Ran, rule.ID)
			target := urlKey(u)
			if rule.From == "" {
				if !linkedFromAny(links, target) {
					o.Findings = append(o.Findings, rule.finding(p.Page, "no other page of the run links to it"))
				}
				out[p.Page] = o
				continue
			}
			parent := string(rule.matchRe.ExpandString(nil, rule.From, p.Page, m))
			pu, err := url.Parse(parent)
			switch set, ok := links[urlKey(pu)]; {
			case err != nil || !ok:
				o.Findings = append(o.Findings, rule.finding(p.Page, "its parent %s is not part of the run, the link cannot be checked", parent))
			case !set[target]:
				o.Findings = append(o.Findings, rule.finding(p.Page, "not linked from %s", parent))
			}
			out[p.Page] = o
		}
	}
	return out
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

func lintLinkedFrom(rule *Rule, add func(string, string, ...any)) {
	if rule.Match == "" {
		add("match", "match is required, the regex of the urls that have to be linked")
		return
	}
	re, err := regexp.Compile(rule.Match)
	if err != nil {
		add("match", "regex: %v", err)
		return
	}
	rule.matchRe = re
	if re.NumSubexp() == 0 && strings.Contains(rule.From, "$") {
		add("from", "from refers to a capture group, match has none")
	}
}

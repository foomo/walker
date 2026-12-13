package sitecheck

import (
	"cmp"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
)

// refRuleTypes read, from every page, the urls it names under a key: the
// reciprocal rule compares the pages with each other, the sitemap rules with
// the sitemaps
var refRuleTypes = []RuleType{RuleTypeReciprocal, RuleTypeSitemapCoverage, RuleTypeSitemapAgree}

func (rule *Rule) readsRefs() bool { return slices.Contains(refRuleTypes, rule.Type) }

// PageRefSets are the reference sets of one page.
type PageRefSets struct {
	Page string
	Sets []vo.RefSet
}

func (p PageRefSets) forRule(id string) (vo.RefSet, bool) {
	for _, s := range p.Sets {
		if s.Rule == id {
			return s, true
		}
	}
	return vo.RefSet{}, false
}

// keyOf applies key-regex to a key: the first capture group, the whole match
// without one. A key that does not match is dropped, as is every key without a
// key-regex that is empty. Keys are compared case-insensitively, but kept as
// the page spells them.
func (rule *Rule) keyOf(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if rule.keyRe != nil {
		m := rule.keyRe.FindStringSubmatch(raw)
		switch {
		case m == nil:
			return "", false
		case len(m) > 1:
			raw = m[1]
		default:
			raw = m[0]
		}
	}
	return raw, true
}

// CollectRefs reads, for every reciprocal, sitemap-coverage and sitemap-agree
// rule that applies to the page, the urls its sources select: the href of the
// selected elements resolved against the page, without fragment, with the key
// the element carries. What is not an http(s) url is left out, so are elements
// whose key key-regex does not match. The urls are distinct and sorted.
func (r *Rules) CollectRefs(doc *goquery.Document, pageURL *url.URL) []vo.RefSet {
	var out []vo.RefSet
	for rule := range r.rules(refRuleTypes...) {
		if !rule.appliesTo(doc, pageURL) {
			continue
		}
		seen := map[vo.Ref]bool{}
		var refs []vo.Ref
		for _, source := range rule.Sources {
			doc.FindMatcher(source.sel).Each(func(_ int, s *goquery.Selection) {
				href, ok := s.Attr(source.Attr)
				if !ok {
					return
				}
				resolved := resolveSubresource(pageURL, href)
				if resolved == "" {
					return
				}
				ref := vo.Ref{URL: resolved}
				if rule.Key != "" {
					key, ok := rule.keyOf(s.AttrOr(rule.Key, ""))
					if !ok {
						return
					}
					ref.Key = key
				}
				if !seen[ref] {
					seen[ref] = true
					refs = append(refs, ref)
				}
			})
		}
		slices.SortFunc(refs, func(a, b vo.Ref) int {
			return cmp.Or(cmp.Compare(a.URL, b.URL), cmp.Compare(a.Key, b.Key))
		})
		out = append(out, vo.RefSet{Rule: rule.ID, Refs: refs})
	}
	return out
}

type refPage struct {
	page string
	refs []vo.Ref
}

// refPages indexes the pages that have a reference set for the rule by url
func refPages(rule *Rule, pages []PageRefSets) (index map[string]*refPage, order []*refPage) {
	index = map[string]*refPage{}
	sorted := slices.Clone(pages)
	slices.SortStableFunc(sorted, func(a, b PageRefSets) int { return cmp.Compare(a.Page, b.Page) })
	for _, p := range sorted {
		key := urlKeyOf(p.Page)
		if _, dup := index[key]; dup {
			continue
		}
		rp := &refPage{page: p.Page}
		if set, ok := p.forRule(rule.ID); ok {
			rp.refs = set.Refs
		}
		index[key] = rp
		order = append(order, rp)
	}
	return index, order
}

func keysFor(refs []vo.Ref, target string) []string {
	var keys []string
	for _, r := range refs {
		if urlKeyOf(r.URL) == target && !slices.Contains(keys, r.Key) {
			keys = append(keys, r.Key)
		}
	}
	return keys
}

func containsFold(keys []string, key string) bool {
	return slices.ContainsFunc(keys, func(k string) bool { return strings.EqualFold(k, key) })
}

// CheckReciprocal judges the pages that name each other: every page a page of
// the run names has to name that page back. With a key the name it gives has
// to be one the page gives itself (the key of its own entry). A page outside
// the run cannot be judged, which is a finding of the page that names it unless
// the rule is optional. With self a page that names others has to name itself. A page that lacks the return reference gets the
// finding, so the findings are by page.
func (r *Rules) CheckReciprocal(pages []PageRefSets) map[string]Outcome {
	out := outcomes{}
	for rule := range r.rules(RuleTypeReciprocal) {
		index, order := refPages(rule, pages)
		for _, p := range order {
			if len(p.refs) == 0 {
				continue
			}
			selfKey := urlKeyOf(p.page)
			own := keysFor(p.refs, selfKey)
			out.ran(p.page, rule.ID)
			if rule.Self && !slices.ContainsFunc(p.refs, func(ref vo.Ref) bool { return urlKeyOf(ref.URL) == selfKey }) {
				out.fail(p.page, rule.finding(p.page, "%s does not name itself", p.page))
			}
			targets := map[string]string{}
			for _, ref := range p.refs {
				if k := urlKeyOf(ref.URL); k != selfKey {
					targets[k] = ref.URL
				}
			}
			keys := slices.Sorted(maps.Keys(targets))
			for _, k := range keys {
				target := index[k]
				if target == nil {
					if !rule.Optional {
						out.fail(p.page, rule.finding(p.page, "references %s, which is not a page of the run, so its return reference cannot be checked", targets[k]))
					}
					continue
				}
				back := keysFor(target.refs, selfKey)
				var msg string
				switch {
				case len(back) == 0:
					msg = p.page + " references it" + asKeys(keysFor(p.refs, k)) + ", it does not reference " + p.page + " back"
				case rule.Key != "" && len(own) > 0 && !slices.ContainsFunc(back, func(b string) bool { return containsFold(own, b) }):
					msg = p.page + " calls itself " + strings.Join(own, ", ") + ", it names it " + strings.Join(back, ", ")
				}
				if msg == "" {
					continue
				}
				out.fail(target.page, rule.finding(target.page, "%s", msg))
			}
		}
	}
	return out
}

// asKeys is " as k1, k2" for the keys that are set, nothing without
func asKeys(keys []string) string {
	keys = slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return k == "" })
	if len(keys) == 0 {
		return ""
	}
	return " as " + strings.Join(keys, ", ")
}

func lintRefRule(rule *Rule, l *linter) {
	if len(rule.Sources) == 0 {
		l.addf("sources", "sources is required")
	}
	for i := range rule.Sources {
		s := &rule.Sources[i]
		var ok bool
		if s.sel, ok = compileSelector(s.Select); !ok {
			l.addf("sources", "invalid selector %q", s.Select)
		}
		if s.Attr == "" || s.Text || s.Regex != "" || len(s.JSONLD) > 0 || len(s.InType) > 0 || s.Header != "" {
			l.addf("sources", "%q: a source of this rule reads the url from an attr, nothing else", s.Select)
		}
	}
	if rule.KeyRegex != "" {
		if rule.Key == "" {
			l.addf("key-regex", "key-regex needs key")
		}
		re, err := regexp.Compile(rule.KeyRegex)
		if err != nil {
			l.addf("key-regex", "regex: %v", err)
		}
		rule.keyRe = re
	}
}

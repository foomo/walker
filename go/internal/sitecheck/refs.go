package sitecheck

import (
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/andybalholm/cascadia"
	"github.com/foomo/walker/go/internal/vo"
)

// refRuleTypes read, from every page, the urls it names under a key: the
// reciprocal rule compares the pages with each other, the sitemap rules with
// the sitemaps
var refRuleTypes = []string{"reciprocal", "sitemap-coverage", "sitemap-agree"}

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
	for i := range r.List {
		rule := &r.List[i]
		if !rule.readsRefs() || !r.active(rule) || !rule.appliesTo(doc, pageURL) {
			continue
		}
		seen := map[vo.Ref]bool{}
		var refs []vo.Ref
		for _, source := range rule.Sources {
			doc.Find(source.Select).Each(func(_ int, s *goquery.Selection) {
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
		sort.Slice(refs, func(i, j int) bool {
			if refs[i].URL != refs[j].URL {
				return refs[i].URL < refs[j].URL
			}
			return refs[i].Key < refs[j].Key
		})
		out = append(out, vo.RefSet{Rule: rule.ID, Refs: refs})
	}
	return out
}

func refURLKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return urlKey(u)
}

type refPage struct {
	page string
	refs []vo.Ref
}

// refPages indexes the pages that have a reference set for the rule by url
func refPages(rule *Rule, pages []PageRefSets) (index map[string]*refPage, order []*refPage) {
	index = map[string]*refPage{}
	sorted := slices.Clone(pages)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Page < sorted[j].Page })
	for _, p := range sorted {
		key := refURLKey(p.Page)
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
		if refURLKey(r.URL) == target && !slices.Contains(keys, r.Key) {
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
	out := map[string]Outcome{}
	for i := range r.List {
		rule := &r.List[i]
		if rule.Type != "reciprocal" || !r.active(rule) {
			continue
		}
		index, order := refPages(rule, pages)
		for _, p := range order {
			if len(p.refs) == 0 {
				continue
			}
			selfKey := refURLKey(p.page)
			own := keysFor(p.refs, selfKey)
			o := out[p.page]
			o.Ran = append(o.Ran, rule.ID)
			if rule.Self && !slices.ContainsFunc(p.refs, func(r vo.Ref) bool { return refURLKey(r.URL) == selfKey }) {
				o.Findings = append(o.Findings, rule.finding(p.page, "%s does not name itself", p.page))
			}
			out[p.page] = o
			targets := map[string]string{}
			for _, ref := range p.refs {
				if k := refURLKey(ref.URL); k != selfKey {
					targets[k] = ref.URL
				}
			}
			keys := make([]string, 0, len(targets))
			for k := range targets {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				target := index[k]
				if target == nil {
					if !rule.Optional {
						o := out[p.page]
						o.Findings = append(o.Findings, rule.finding(p.page, "references %s, which is not a page of the run, so its return reference cannot be checked", targets[k]))
						out[p.page] = o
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
				o := out[target.page]
				if !slices.Contains(o.Ran, rule.ID) {
					o.Ran = append(o.Ran, rule.ID)
				}
				o.Findings = append(o.Findings, rule.finding(target.page, "%s", msg))
				out[target.page] = o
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

func lintRefRule(rule *Rule, add func(string, string, ...any)) {
	if len(rule.Sources) == 0 {
		add("sources", "sources is required")
	}
	for _, s := range rule.Sources {
		if _, err := cascadia.Compile(s.Select); err != nil || strings.TrimSpace(s.Select) == "" {
			add("sources", "invalid selector %q", s.Select)
		}
		if s.Attr == "" || s.Text || s.Regex != "" || len(s.JSONLD) > 0 || len(s.InType) > 0 || s.Header != "" {
			add("sources", "%q: a source of this rule reads the url from an attr, nothing else", s.Select)
		}
	}
	if rule.KeyRegex != "" {
		if rule.Key == "" {
			add("key-regex", "key-regex needs key")
		}
		re, err := regexp.Compile(rule.KeyRegex)
		if err != nil {
			add("key-regex", "regex: %v", err)
		}
		rule.keyRe = re
	}
}

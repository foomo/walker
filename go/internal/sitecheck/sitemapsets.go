package sitecheck

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/foomo/walker/go/internal/vo"
)

type sitemapDoc struct {
	index   bool
	entries []vo.SitemapEntry
}

// parseSitemapDoc reads a sitemap by entry: the loc of every url (or sitemap)
// element and the link elements inside it, with their attributes. Elements
// nested deeper, such as the image:loc of an image sitemap, are not the loc of
// the entry.
func parseSitemapDoc(body []byte) (sitemapDoc, error) {
	dec := xml.NewDecoder(bytes.NewReader(body))
	dec.Strict = false
	var (
		doc     sitemapDoc
		depth   int
		root    string
		current *vo.SitemapEntry
	)
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return sitemapDoc{}, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch {
			case depth == 1:
				root = t.Name.Local
				if root != "urlset" && root != "sitemapindex" {
					return sitemapDoc{}, errors.New("not a sitemap: the root element is " + root)
				}
				doc.index = root == "sitemapindex"
			case depth == 2 && (t.Name.Local == "url" || t.Name.Local == "sitemap"):
				current = &vo.SitemapEntry{}
			case depth == 3 && current != nil && t.Name.Local == "loc":
				var text string
				if err := dec.DecodeElement(&text, &t); err != nil {
					return sitemapDoc{}, err
				}
				depth--
				current.Loc = strings.TrimSpace(text)
			case depth == 3 && current != nil && t.Name.Local == "link":
				link := vo.SitemapLink{Attrs: map[string]string{}}
				for _, a := range t.Attr {
					link.Attrs[a.Name.Local] = strings.TrimSpace(a.Value)
				}
				link.Href = link.Attrs["href"]
				current.Links = append(current.Links, link)
			}
		case xml.EndElement:
			if depth == 2 && current != nil {
				doc.entries = append(doc.entries, *current)
				current = nil
			}
			depth--
		}
	}
	if root == "" {
		return sitemapDoc{}, errors.New("not a sitemap: no xml root element")
	}
	return doc, nil
}

// SitemapLocs are the locs of a sitemap, in document order; index says that
// they are the urls of other sitemaps.
func SitemapLocs(body []byte) (locs []string, index bool, err error) {
	doc, err := parseSitemapDoc(body)
	if err != nil {
		return nil, false, err
	}
	for _, e := range doc.entries {
		if e.Loc != "" {
			locs = append(locs, e.Loc)
		}
	}
	return locs, doc.index, nil
}

// HasSitemapSetRules reports whether a rule compares the sitemaps with the
// pages, so the entries of a probed sitemap are worth keeping.
func (r *Rules) HasSitemapSetRules() bool {
	for i := range r.List {
		rule := &r.List[i]
		if (rule.Type == "sitemap-coverage" || rule.Type == "sitemap-agree") && r.active(rule) {
			return true
		}
	}
	return false
}

// CollectSitemaps reads the sitemap behind a probe for the sitemap-coverage
// and sitemap-agree rules: the entries of the sitemap, or of every sitemap of
// an index (loaded with fetch, two levels deep). A sitemap that cannot be
// loaded or read comes back with its Error set.
func (r *Rules) CollectSitemaps(body []byte, loc *url.URL, fetch SitemapFetcher) []vo.SitemapSet {
	if !r.HasSitemapSetRules() {
		return nil
	}
	var out []vo.SitemapSet
	var walk func(body []byte, loc *url.URL, depth int)
	walk = func(body []byte, loc *url.URL, depth int) {
		doc, err := parseSitemapDoc(body)
		if err != nil {
			out = append(out, vo.SitemapSet{URL: loc.String(), Error: err.Error()})
			return
		}
		if !doc.index {
			out = append(out, vo.SitemapSet{URL: loc.String(), Entries: doc.entries})
			return
		}
		if depth >= maxSitemapDepth || fetch == nil {
			return
		}
		for _, e := range doc.entries {
			child, err := loc.Parse(e.Loc)
			if err != nil || e.Loc == "" {
				continue
			}
			childBody, err := fetch(child.String())
			if err != nil {
				out = append(out, vo.SitemapSet{URL: child.String(), Error: err.Error()})
				continue
			}
			walk(childBody, child, depth+1)
		}
	}
	walk(body, loc, 0)
	for i := range out {
		out[i].Probe = loc.String()
	}
	return out
}

// sitemapsFor is the pattern for the sitemaps that belong to a key, nil for all
func (rule *Rule) sitemapsFor(key string, cache map[string]*regexp.Regexp) *regexp.Regexp {
	if rule.Sitemaps == "" {
		return nil
	}
	pattern := strings.ReplaceAll(rule.Sitemaps, "{key}", regexp.QuoteMeta(key))
	if re, ok := cache[pattern]; ok {
		return re
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		re = regexp.MustCompile(`$^`)
	}
	cache[pattern] = re
	return re
}

func (rule *Rule) sitemapsLabel(key string) string {
	return strings.ReplaceAll(rule.Sitemaps, "{key}", regexp.QuoteMeta(key))
}

func matchesSitemap(re *regexp.Regexp, sitemap string) bool {
	return re == nil || re.MatchString(sitemap)
}

// sitemapScope is the part of a rule's view that the sitemap rules share: the
// pages, the loaded sitemaps once each, and what they list
type sitemapScope struct {
	rule  *Rule
	cache map[string]*regexp.Regexp
	index map[string]*refPage
	pages []*refPage
	sets  []vo.SitemapSet
	// listed holds the urlKeys of the entries of each sitemap by sitemap url
	listed map[string]map[string]bool
	// keys are the distinct keys the pages use
	keys []string
}

func newSitemapScope(rule *Rule, pages []PageRefSets, sets []vo.SitemapSet) *sitemapScope {
	s := &sitemapScope{rule: rule, cache: map[string]*regexp.Regexp{}, listed: map[string]map[string]bool{}}
	s.index, s.pages = refPages(rule, pages)
	seen := map[string]bool{}
	for _, set := range sets {
		if seen[set.URL] {
			continue
		}
		seen[set.URL] = true
		s.sets = append(s.sets, set)
		l := map[string]bool{}
		for _, e := range set.Entries {
			l[refURLKey(e.Loc)] = true
		}
		s.listed[set.URL] = l
	}
	sort.Slice(s.sets, func(i, j int) bool { return s.sets[i].URL < s.sets[j].URL })
	for _, p := range s.pages {
		for _, ref := range p.refs {
			if !slices.Contains(s.keys, ref.Key) {
				s.keys = append(s.keys, ref.Key)
			}
		}
	}
	sort.Strings(s.keys)
	return s
}

// inScope says whether the rule looks at a sitemap: it matches the pattern for
// one of the keys the pages use
func (s *sitemapScope) inScope(sitemap string) bool {
	if s.rule.Sitemaps == "" {
		return true
	}
	return slices.ContainsFunc(s.keys, func(k string) bool { return matchesSitemap(s.rule.sitemapsFor(k, s.cache), sitemap) })
}

func (s *sitemapScope) add(out map[string]Outcome, subject string, finding *vo.CheckFinding) {
	o := out[subject]
	if !slices.Contains(o.Ran, s.rule.ID) {
		o.Ran = append(o.Ran, s.rule.ID)
	}
	if finding != nil {
		o.Findings = append(o.Findings, *finding)
	}
	out[subject] = o
}

// CheckSitemapCoverage compares what the pages name with what the sitemaps
// list. Every url a page names has to be listed by a sitemap that matches the
// rule's sitemaps pattern for its key, a finding of that page; every url such a
// sitemap lists has to be named by a page of the run under a key that belongs
// to the sitemap, a finding of the probe the sitemap came from. expect narrows
// it to one direction: referenced-listed or listed-referenced. The second
// direction needs the pages of the run to be all the pages the sitemaps list.
func (r *Rules) CheckSitemapCoverage(pages []PageRefSets, sets []vo.SitemapSet) map[string]Outcome {
	out := map[string]Outcome{}
	for i := range r.List {
		rule := &r.List[i]
		if rule.Type != "sitemap-coverage" || !r.active(rule) {
			continue
		}
		s := newSitemapScope(rule, pages, sets)
		both := len(rule.Expect) == 0
		if both || rule.Expect.contains("referenced-listed") {
			s.referencedListed(out)
		}
		if both || rule.Expect.contains("listed-referenced") {
			s.listedReferenced(out)
		}
		s.loadErrors(out)
	}
	return out
}

func (s *sitemapScope) loadErrors(out map[string]Outcome) {
	for _, set := range s.sets {
		if set.Error != "" && s.inScope(set.URL) {
			f := s.rule.finding(set.URL, "sitemap not loaded: %s", set.Error)
			s.add(out, set.Probe, &f)
		}
	}
}

func (s *sitemapScope) referencedListed(out map[string]Outcome) {
	rule := s.rule
	for _, p := range s.pages {
		if len(p.refs) == 0 {
			continue
		}
		s.add(out, p.page, nil)
		byKey := map[string][]vo.Ref{}
		var keys []string
		for _, ref := range p.refs {
			if _, ok := byKey[ref.Key]; !ok {
				keys = append(keys, ref.Key)
			}
			byKey[ref.Key] = append(byKey[ref.Key], ref)
		}
		for _, key := range keys {
			re := rule.sitemapsFor(key, s.cache)
			var matching []vo.SitemapSet
			unreadable := false
			for _, set := range s.sets {
				if matchesSitemap(re, set.URL) {
					matching = append(matching, set)
					unreadable = unreadable || set.Error != ""
				}
			}
			if unreadable {
				continue
			}
			if len(matching) == 0 {
				f := rule.finding(p.page, "no sitemap matching %s was loaded, so what it references%s cannot be checked", rule.sitemapsLabel(key), asKeys([]string{key}))
				s.add(out, p.page, &f)
				continue
			}
			for _, ref := range byKey[key] {
				if !slices.ContainsFunc(matching, func(set vo.SitemapSet) bool { return s.listed[set.URL][refURLKey(ref.URL)] }) {
					f := rule.finding(p.page, "references %s%s, which the sitemaps matching %s do not list", ref.URL, asKeys([]string{key}), rule.sitemapsLabel(key))
					s.add(out, p.page, &f)
				}
			}
		}
	}
}

func (s *sitemapScope) listedReferenced(out map[string]Outcome) {
	rule := s.rule
	named := map[string][]string{}
	for _, p := range s.pages {
		for _, ref := range p.refs {
			k := refURLKey(ref.URL)
			if !slices.Contains(named[k], ref.Key) {
				named[k] = append(named[k], ref.Key)
			}
		}
	}
	for _, set := range s.sets {
		if set.Error != "" || !s.inScope(set.URL) {
			continue
		}
		s.add(out, set.Probe, nil)
		for _, e := range set.Entries {
			ok := slices.ContainsFunc(named[refURLKey(e.Loc)], func(key string) bool {
				return matchesSitemap(rule.sitemapsFor(key, s.cache), set.URL)
			})
			if !ok {
				suffix := ""
				if rule.Sitemaps != "" {
					suffix = " for this sitemap"
				}
				f := rule.finding(set.URL, "lists %s, which no page of the run references%s", e.Loc, suffix)
				s.add(out, set.Probe, &f)
			}
		}
	}
}

// CheckSitemapAgree compares the references a page makes in its html with the
// links of its entry in each sitemap the rule looks at: the same urls under
// the same keys. A page that is not part of the run, or that the rule does not
// apply to, is not judged. With optional a sitemap entry without links passes,
// so the sitemap may leave them to the page. The findings are by page.
func (r *Rules) CheckSitemapAgree(pages []PageRefSets, sets []vo.SitemapSet) map[string]Outcome {
	out := map[string]Outcome{}
	for i := range r.List {
		rule := &r.List[i]
		if rule.Type != "sitemap-agree" || !r.active(rule) {
			continue
		}
		s := newSitemapScope(rule, pages, sets)
		for _, set := range s.sets {
			if set.Error != "" || !s.inScope(set.URL) {
				continue
			}
			base, err := url.Parse(set.URL)
			if err != nil {
				continue
			}
			for _, e := range set.Entries {
				p := s.index[refURLKey(e.Loc)]
				if p == nil || !hasRefSet(pages, p.page, rule.ID) {
					continue
				}
				fromSitemap := rule.sitemapRefs(e, base)
				if len(fromSitemap) == 0 && rule.Optional {
					continue
				}
				s.add(out, p.page, nil)
				onlyHead, onlySitemap := refDifference(p.refs, fromSitemap)
				if len(onlyHead)+len(onlySitemap) == 0 {
					continue
				}
				var parts []string
				if len(onlyHead) > 0 {
					parts = append(parts, "only in the head "+strings.Join(onlyHead, ", "))
				}
				if len(onlySitemap) > 0 {
					parts = append(parts, "only in the sitemap "+strings.Join(onlySitemap, ", "))
				}
				f := rule.finding(p.page, "the head and the sitemap entry in %s differ: %s", set.URL, strings.Join(parts, "; "))
				s.add(out, p.page, &f)
			}
		}
	}
	return out
}

func hasRefSet(pages []PageRefSets, page, rule string) bool {
	for _, p := range pages {
		if p.Page == page {
			_, ok := p.forRule(rule)
			return ok
		}
	}
	return false
}

// sitemapRefs reads the links of a sitemap entry like CollectRefs reads a page
func (rule *Rule) sitemapRefs(e vo.SitemapEntry, base *url.URL) []vo.Ref {
	var refs []vo.Ref
	for _, l := range e.Links {
		resolved := resolveSubresource(base, l.Href)
		if resolved == "" {
			continue
		}
		ref := vo.Ref{URL: resolved}
		if rule.Key != "" {
			key, ok := rule.keyOf(l.Attrs[rule.Key])
			if !ok {
				continue
			}
			ref.Key = key
		}
		refs = append(refs, ref)
	}
	return refs
}

func refDifference(head, sitemap []vo.Ref) (onlyHead, onlySitemap []string) {
	norm := func(r vo.Ref) string { return strings.ToLower(r.Key) + "\x00" + refURLKey(r.URL) }
	show := func(r vo.Ref) string {
		if r.Key == "" {
			return r.URL
		}
		return r.Key + "=" + r.URL
	}
	inHead, inSitemap := map[string]bool{}, map[string]bool{}
	for _, r := range head {
		inHead[norm(r)] = true
	}
	for _, r := range sitemap {
		inSitemap[norm(r)] = true
	}
	seen := map[string]bool{}
	for _, r := range head {
		if !inSitemap[norm(r)] && !seen[norm(r)] {
			seen[norm(r)] = true
			onlyHead = append(onlyHead, show(r))
		}
	}
	for _, r := range sitemap {
		if !inHead[norm(r)] && !seen[norm(r)] {
			seen[norm(r)] = true
			onlySitemap = append(onlySitemap, show(r))
		}
	}
	sort.Strings(onlyHead)
	sort.Strings(onlySitemap)
	return onlyHead, onlySitemap
}

func lintSitemapSetRule(rule *Rule, add func(string, string, ...any)) {
	if rule.Sitemaps != "" {
		if strings.Contains(rule.Sitemaps, "{key}") && rule.Key == "" {
			add("sitemaps", "{key} needs key")
		}
		if _, err := regexp.Compile(strings.ReplaceAll(rule.Sitemaps, "{key}", "x")); err != nil {
			add("sitemaps", "sitemaps regex: %v", err)
		}
	}
	for _, e := range rule.Expect {
		switch {
		case rule.Type == "sitemap-coverage" && (e == "referenced-listed" || e == "listed-referenced"):
		default:
			add("expect", "expect is referenced-listed or listed-referenced for sitemap-coverage rules, and not for sitemap-agree rules")
		}
	}
}

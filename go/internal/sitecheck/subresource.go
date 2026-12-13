package sitecheck

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
)

// CollectSubresources lists the urls of the page that the subresource rules
// select, for each rule once and sorted. Relative urls resolve against pageURL;
// data: uris, fragments and anything but http(s) are left out.
func (r *Rules) CollectSubresources(doc *goquery.Document, pageURL *url.URL) []vo.SubresourceRef {
	var refs []vo.SubresourceRef
	for rule := range r.rules(fetchedURLRuleTypes...) {
		if !rule.appliesTo(doc, pageURL) {
			continue
		}
		found := map[string]bool{}
		for _, sel := range rule.selectors {
			doc.FindMatcher(sel).Each(func(_ int, s *goquery.Selection) {
				var raw []string
				switch rule.Attr {
				case "", "srcset":
					if src, ok := s.Attr("src"); ok && rule.Attr == "" {
						raw = append(raw, src)
					}
					if srcset, ok := s.Attr("srcset"); ok {
						raw = append(raw, srcsetURLs(srcset)...)
					}
				default:
					if value, ok := s.Attr(rule.Attr); ok {
						raw = append(raw, value)
					}
				}
				for _, value := range raw {
					if u := resolveSubresource(pageURL, value); u != "" {
						found[u] = true
					}
				}
			})
		}
		urls := slices.Sorted(maps.Keys(found))
		declared := rule.declaredSizes(doc)
		for _, u := range urls {
			refs = append(refs, vo.SubresourceRef{Rule: rule.ID, URL: u, Declared: declared})
		}
	}
	return refs
}

func resolveSubresource(pageURL *url.URL, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "#") {
		return ""
	}
	u, err := pageURL.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	u.Fragment, u.User = "", nil
	return u.String()
}

// srcsetURLs are the candidate urls of a srcset value. A candidate ends at
// whitespace and its descriptor at the next comma, so a comma inside a url
// (w_100,h_100) does not split it, a comma at the end of a url does.
func srcsetURLs(srcset string) []string {
	var urls []string
	for rest := srcset; ; {
		rest = strings.TrimLeft(rest, " \t\r\n\f,")
		if rest == "" {
			return urls
		}
		end := strings.IndexAny(rest, " \t\r\n\f")
		if end < 0 {
			end = len(rest)
		}
		candidate := rest[:end]
		rest = rest[end:]
		if trimmed := strings.TrimRight(candidate, ","); trimmed != candidate {
			// no descriptor, the comma ended the candidate
			candidate = trimmed
		} else if comma := strings.IndexByte(rest, ','); comma >= 0 {
			rest = rest[comma+1:]
		} else {
			rest = ""
		}
		if candidate != "" {
			urls = append(urls, candidate)
		}
	}
}

// PageRefs are the subresource urls one page references.
type PageRefs struct {
	Page string
	Refs []vo.SubresourceRef
}

// SubresourceTarget is one url a subresource rule checks.
type SubresourceTarget struct {
	Rule string
	URL  string
	// Source is the page that referenced the url, the first one in sorted order
	Source string
	// Headers are the request headers of the rule
	Headers http.Header
	// Declared are what the referencing page states about the url, see
	// vo.SubresourceRef
	Declared map[string]string

	rule *Rule
}

// FetchKey is the same for targets that need the same response: the url and
// the request headers.
func (t SubresourceTarget) FetchKey() string {
	names := slices.Sorted(maps.Keys(t.Headers))
	var b strings.Builder
	b.WriteString(t.URL)
	for _, name := range names {
		fmt.Fprintf(&b, "\n%s: %s", name, strings.Join(t.Headers[name], ", "))
	}
	return b.String()
}

// SelectSubresources decides what is fetched: for every rule the distinct urls
// of all pages, sorted, cut to its sample (0 keeps them all). The result is in
// the order of the rules, then by url, so two runs check the same urls.
func (r *Rules) SelectSubresources(pages []PageRefs) []SubresourceTarget {
	sources := map[string]map[string]string{}
	declared := map[string]map[string]map[string]string{}
	for _, page := range pages {
		for _, ref := range page.Refs {
			byURL := sources[ref.Rule]
			if byURL == nil {
				byURL = map[string]string{}
				sources[ref.Rule] = byURL
				declared[ref.Rule] = map[string]map[string]string{}
			}
			if first, ok := byURL[ref.URL]; !ok || page.Page < first {
				byURL[ref.URL] = page.Page
				declared[ref.Rule][ref.URL] = ref.Declared
			}
		}
	}
	var targets []SubresourceTarget
	for i := range r.List {
		rule := &r.List[i]
		byURL := sources[rule.ID]
		if !slices.Contains(fetchedURLRuleTypes, rule.Type) || len(byURL) == 0 {
			continue
		}
		urls := slices.Sorted(maps.Keys(byURL))
		if rule.Sample > 0 && len(urls) > rule.Sample {
			urls = urls[:rule.Sample]
		}
		headers := rule.requestHeaders()
		for _, u := range urls {
			targets = append(targets, SubresourceTarget{Rule: rule.ID, URL: u, Source: byURL[u], Headers: headers, Declared: declared[rule.ID][u], rule: rule})
		}
	}
	return targets
}

func (rule *Rule) requestHeaders() http.Header {
	if rule.Request == nil || len(rule.Request.Headers) == 0 {
		return nil
	}
	h := http.Header{}
	for name, value := range rule.Request.Headers {
		h.Set(name, value)
	}
	return h
}

// CheckSubresource runs the check of the rule on the response to the request of t.
// The findings are about t.URL, also if the response came after redirects.
func (t SubresourceTarget) CheckSubresource(ev vo.ResponseEvidence, body []byte) []vo.CheckFinding {
	switch t.rule.Check {
	case CheckTypeCanonical:
		return t.located(t.rule.checkCanonical(t.URL, ev, body))
	case CheckTypeImage:
		return t.located(t.rule.checkImage(t.URL, ev, body, t.Declared))
	case CheckTypeFontDisplay:
		return t.located(t.rule.checkFontDisplay(t.URL, ev, body))
	case CheckTypeIndexable:
		return t.located(t.rule.checkIndexable(t.URL, ev, body))
	}
	findings, _ := t.rule.evaluate(RuleType(t.rule.Check), ev)
	return t.located(findings)
}

// answered is the final hop of a request the rule applies to, if it is a 2xx
func (rule *Rule) answered(ev vo.ResponseEvidence) (vo.Hop, bool) {
	if len(ev.Hops) == 0 || len(rule.hops(ev)) == 0 {
		return vo.Hop{}, false
	}
	final := ev.Hops[len(ev.Hops)-1]
	return final, is2xx(final.Status)
}

func is2xx(status int) bool { return status >= 200 && status <= 299 }

func contentTypeOf(h vo.Hop) string { return first(h.Headers["Content-Type"]) }

// NeedsBody reports whether the check reads the response body.
func (t SubresourceTarget) NeedsBody() bool {
	return slices.Contains(bodyCheckTypes, t.rule.Check)
}

// Failed is the finding for a subresource that could not be fetched.
func (t SubresourceTarget) Failed(err error) vo.CheckFinding {
	return t.located([]vo.CheckFinding{t.rule.finding(t.URL, "request failed: %v", err)})[0]
}

func (t SubresourceTarget) located(findings []vo.CheckFinding) []vo.CheckFinding {
	for i := range findings {
		findings[i].URL, findings[i].Source = t.URL, t.Source
	}
	return findings
}

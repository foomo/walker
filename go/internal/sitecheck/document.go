package sitecheck

import (
	"net/url"
	"slices"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
)

type reference struct {
	tag, attr, raw string
}

var subresourceAttrs = []struct{ selector, tag, attr string }{
	{"img[src]", "img", "src"},
	{"img[srcset]", "img", "srcset"},
	{"source[src]", "source", "src"},
	{"source[srcset]", "source", "srcset"},
	{"script[src]", "script", "src"},
	{"iframe[src]", "iframe", "src"},
	{"video[src]", "video", "src"},
	{"video[poster]", "video", "poster"},
	{"audio[src]", "audio", "src"},
	{"embed[src]", "embed", "src"},
	{"object[data]", "object", "data"},
}

var loadedLinkRels = []string{"stylesheet", "preload", "modulepreload", "prefetch", "icon", "apple-touch-icon"}

// EvaluateDocument runs the content rules on a parsed page. Relative references
// resolve against pageURL, so they take the page's own scheme.
func (r *Rules) EvaluateDocument(doc *goquery.Document, pageURL *url.URL) []vo.CheckFinding {
	return r.CheckDocument(doc, pageURL).Findings
}

// CheckDocument is EvaluateDocument that also says which rules ran. It judges
// a page that answered 200.
func (r *Rules) CheckDocument(doc *goquery.Document, pageURL *url.URL) Outcome {
	return r.CheckPage(doc, pageURL, PageContext{})
}

// CheckPage is CheckDocument for a page with its response: the rules that
// judge pages answered with other statuses (on-status) and the ones limited
// by robots.txt or by a noindex run on it.
func (r *Rules) CheckPage(doc *goquery.Document, pageURL *url.URL, pc PageContext) Outcome {
	var out Outcome
	for i := range r.List {
		rule := &r.List[i]
		if !r.active(rule) {
			continue
		}
		applies, problem := rule.appliesToPage(doc, pageURL, pc)
		if !applies {
			continue
		}
		if problem != "" {
			out.Ran = append(out.Ran, rule.ID)
			out.Findings = append(out.Findings, rule.finding(pageURL.String(), "%s", problem))
			continue
		}
		if rule.Type == "reference" {
			out.Ran = append(out.Ran, rule.ID)
			out.Findings = append(out.Findings, rule.checkReference(doc, pageURL)...)
			continue
		}
		if findings, ran, handled := r.checkContent(rule, doc, pageURL, pc.headers()); handled {
			if ran {
				out.Ran = append(out.Ran, rule.ID)
			}
			out.Findings = append(out.Findings, findings...)
			continue
		}
		var refs []reference
		switch rule.Type {
		case "subresource-scheme":
			refs = subresources(doc)
		case "link-scheme":
			refs = links(doc)
		default:
			continue
		}
		out.Ran = append(out.Ran, rule.ID)
		for _, ref := range refs {
			resolved, err := pageURL.Parse(ref.raw)
			if err != nil || resolved.Scheme != rule.Forbid || ignored(resolved.String(), rule.Ignore) {
				continue
			}
			out.Findings = append(out.Findings, rule.finding(pageURL.String(), "%s %s=%s uses %s", ref.tag, ref.attr, ref.raw, rule.Forbid))
		}
	}
	return out
}

func ignored(u string, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(u, p) })
}

func subresources(doc *goquery.Document) []reference {
	var refs []reference
	for _, a := range subresourceAttrs {
		doc.Find(a.selector).Each(func(_ int, s *goquery.Selection) {
			value, _ := s.Attr(a.attr)
			if a.attr != "srcset" {
				refs = append(refs, reference{a.tag, a.attr, value})
				return
			}
			for _, candidate := range strings.Split(value, ",") {
				if fields := strings.Fields(candidate); len(fields) > 0 {
					refs = append(refs, reference{a.tag, a.attr, fields[0]})
				}
			}
		})
	}
	doc.Find("link[href]").Each(func(_ int, s *goquery.Selection) {
		rel, _ := s.Attr("rel")
		for _, token := range strings.Fields(strings.ToLower(rel)) {
			if slices.Contains(loadedLinkRels, token) {
				href, _ := s.Attr("href")
				refs = append(refs, reference{"link", "href", href})
				return
			}
		}
	})
	return refs
}

func links(doc *goquery.Document) []reference {
	var refs []reference
	doc.Find("a[href], area[href]").Each(func(_ int, s *goquery.Selection) {
		href, _ := s.Attr("href")
		refs = append(refs, reference{goquery.NodeName(s), "href", href})
	})
	return refs
}

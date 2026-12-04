package sitecheck

import (
	"net/url"
	"slices"

	"github.com/PuerkitoBio/goquery"
)

var pageRuleTypes = []string{
	"reference", "equal", "oracle", "count", "noscript", "jsonld", "size", "nesting",
	"text", "template", "unique", "cross-page", "subresource", "robots",
	"subresource-scheme", "link-scheme",
}

// fetchedURLRuleTypes read when.url of the url they fetch, not of the page
var fetchedURLRuleTypes = []string{"subresource", "robots"}

func (rule *Rule) readsPage() bool { return slices.Contains(pageRuleTypes, rule.Type) }

// appliesTo says whether a rule that reads a page is for this page: its url
// conditions and the selectors it has or must not have.
func (rule *Rule) appliesTo(doc *goquery.Document, pageURL *url.URL) bool {
	if !rule.readsPage() {
		return true
	}
	w := &rule.When
	if !slices.Contains(fetchedURLRuleTypes, rule.Type) {
		page := pageURL.String()
		if w.urlRe != nil && !w.urlRe.MatchString(page) || w.notURLRe != nil && w.notURLRe.MatchString(page) {
			return false
		}
	}
	for _, sel := range w.hasSel {
		if doc.FindMatcher(sel).Length() == 0 {
			return false
		}
	}
	for _, sel := range w.notHasSel {
		if doc.FindMatcher(sel).Length() > 0 {
			return false
		}
	}
	return true
}

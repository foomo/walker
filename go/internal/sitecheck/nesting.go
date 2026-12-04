package sitecheck

import (
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
	"golang.org/x/net/html"
)

func lintNesting(rule *Rule, add func(string, string, ...any)) {
	if len(rule.Select) == 0 {
		add("select", "select is required")
	}
	if rule.Link != "" && !selectorOK(rule.Link) {
		add("link", "invalid selector %q", rule.Link)
	}
	if len(rule.Expect) > 1 || (len(rule.Expect) == 1 && rule.Expect[0] != "path-descendant") {
		add("expect", "expect is path-descendant, the only mode")
	}
}

// checkNesting requires the own link of every selected item to continue the
// path of the own link of the selected item it is nested in.
func (rule *Rule) checkNesting(doc *goquery.Document, pageURL *url.URL) ([]vo.CheckFinding, bool) {
	items := map[*html.Node]bool{}
	for _, selector := range rule.Select {
		doc.Find(selector).Each(func(_ int, s *goquery.Selection) { items[s.Get(0)] = true })
	}
	linkSelector := rule.Link
	if linkSelector == "" {
		linkSelector = "a[href]"
	}
	parentOf := func(n *html.Node) *html.Node {
		for p := n.Parent; p != nil; p = p.Parent {
			if items[p] {
				return p
			}
		}
		return nil
	}
	own := map[*html.Node]*url.URL{}
	for item := range items {
		goquery.NewDocumentFromNode(item).Find(linkSelector).EachWithBreak(func(_ int, a *goquery.Selection) bool {
			if parentOf(a.Get(0)) != item {
				return true
			}
			href, _ := a.Attr("href")
			if resolved := resolveSubresource(pageURL, href); resolved != "" {
				own[item], _ = url.Parse(resolved)
			}
			return false
		})
	}
	page := pageURL.String()
	var out []vo.CheckFinding
	ran := false
	doc.Find("*").Each(func(_ int, s *goquery.Selection) {
		child := s.Get(0)
		if !items[child] {
			return
		}
		parent := parentOf(child)
		cu, pu := own[child], own[parent]
		if parent == nil || cu == nil || pu == nil || ignored(cu.String(), rule.Ignore) {
			return
		}
		ran = true
		if !underPath(cu, pu) {
			out = append(out, rule.finding(page, "%s is not under its parent %s", cu.String(), pu.String()))
		}
	})
	return out, ran
}

func underPath(child, parent *url.URL) bool {
	if normalizedHost(child) != normalizedHost(parent) {
		return false
	}
	base := strings.TrimRight(parent.Path, "/")
	return strings.HasPrefix(child.Path, base+"/") && strings.TrimRight(child.Path, "/") != base
}

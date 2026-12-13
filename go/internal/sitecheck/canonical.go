package sitecheck

import (
	"bytes"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
)

// checkCanonical judges the final response of a request: its first canonical
// link, resolved against the url that answered, has to be the url that was
// asked for. Responses that are not 2xx html are not its business.
func (rule *Rule) checkCanonical(requested string, ev vo.ResponseEvidence, body []byte) []vo.CheckFinding {
	final, ok := rule.answered(ev)
	if !ok || !strings.Contains(strings.ToLower(contentTypeOf(final)), "html") {
		return nil
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	href, _ := doc.Find("link[rel=canonical]").First().Attr("href")
	href = strings.TrimSpace(href)
	if href == "" {
		return []vo.CheckFinding{rule.finding(requested, "no canonical link")}
	}
	want, errWant := url.Parse(requested)
	base, errBase := url.Parse(final.URL)
	if errWant != nil || errBase != nil {
		return nil
	}
	got, err := base.Parse(href)
	if err != nil {
		return []vo.CheckFinding{rule.finding(requested, "canonical link %q is not a url", href)}
	}
	if sameURL(got, want) {
		return nil
	}
	return []vo.CheckFinding{rule.finding(requested, "canonical link points to %s, want %s", got, want)}
}

package sitecheck

import (
	"bytes"
	"net/http"
	"slices"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
)

// valued directives of X-Robots-Tag, whose colon is not an agent prefix
var valuedRobotsDirectives = []string{"unavailable_after", "max-snippet", "max-image-preview", "max-video-preview"}

// noindexReason says why a response is kept out of the index, empty if nothing
// does: a noindex or none in X-Robots-Tag or, for html, in a robots meta tag.
// Without an agent every user agent counts and the meta tags are robots and
// googlebot; with one, the directives for it and for everybody.
func noindexReason(xRobotsTag []string, doc *goquery.Document, agent string) string {
	agent = strings.ToLower(strings.TrimSpace(agent))
	for _, line := range xRobotsTag {
		who, directives := splitRobotsTag(line)
		if who != "" && agent != "" && who != agent {
			continue
		}
		if blocksIndexing(directives) {
			return "X-Robots-Tag: " + strings.TrimSpace(line)
		}
	}
	if doc == nil {
		return ""
	}
	names := []string{"robots", "googlebot"}
	if agent != "" {
		names = []string{"robots", agent}
	}
	reason := ""
	doc.Find("meta[name]").EachWithBreak(func(_ int, s *goquery.Selection) bool {
		name, _ := s.Attr("name")
		name = strings.ToLower(strings.TrimSpace(name))
		content, _ := s.Attr("content")
		if slices.Contains(names, name) && blocksIndexing(content) {
			reason = "meta " + name + " has " + strings.TrimSpace(content)
			return false
		}
		return true
	})
	return reason
}

func splitRobotsTag(line string) (agent, directives string) {
	prefix, rest, found := strings.Cut(line, ":")
	prefix = strings.ToLower(strings.TrimSpace(prefix))
	if !found || strings.Contains(prefix, ",") || slices.Contains(valuedRobotsDirectives, prefix) {
		return "", line
	}
	return prefix, rest
}

func blocksIndexing(directives string) bool {
	for _, d := range strings.Split(directives, ",") {
		switch strings.ToLower(strings.TrimSpace(d)) {
		case "noindex", "none":
			return true
		}
	}
	return false
}

// responseDocument parses the body of an html response, nil for anything else
func responseDocument(h vo.Hop, body []byte) *goquery.Document {
	if !strings.Contains(strings.ToLower(first(h.Headers["Content-Type"])), "html") || len(body) == 0 {
		return nil
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	return doc
}

// checkIndexable judges the final response of a request: a 2xx that is kept
// out of the index is a finding. Other responses are not its business.
func (rule *Rule) checkIndexable(requested string, ev vo.ResponseEvidence, body []byte) []vo.CheckFinding {
	if len(ev.Hops) == 0 || len(rule.hops(ev)) == 0 {
		return nil
	}
	final := ev.Hops[len(ev.Hops)-1]
	if final.Status < 200 || final.Status > 299 {
		return nil
	}
	if reason := noindexReason(final.Headers[http.CanonicalHeaderKey("X-Robots-Tag")], responseDocument(final, body), rule.Agent); reason != "" {
		return []vo.CheckFinding{rule.finding(requested, "not indexable: %s", reason)}
	}
	return nil
}

package crawler

import (
	"encoding/json"
	"log/slog"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
)

func extractTrimText(txt string) string {
	return strings.Trim(txt, " 	\n")
}

var headingLevels = map[string]int{"h1": 1, "h2": 2, "h3": 3, "h4": 4, "h5": 5, "h6": 6}

// ExtractStructure extract the most important semantic elements out of a html document
func ExtractStructure(doc *goquery.Document) vo.Structure {
	description, _ := doc.Find("meta[name=description]").First().Attr("content")
	robots, _ := doc.Find("meta[name=robots]").First().Attr("content")
	s := vo.Structure{
		Title:       extractTrimText(doc.Find("title").First().Text()),
		Description: extractTrimText(description),
		Robots:      extractTrimText(robots),
	}
	doc.Find("link[rel=prev], link[rel=next], link[rel=canonical]").Each(func(_ int, sel *goquery.Selection) {
		rel, hasRel := sel.Attr("rel")
		href, hasHref := sel.Attr("href")
		if !hasRel || !hasHref {
			return
		}
		switch rel {
		case "canonical":
			s.Canonical = extractTrimText(href)
		case "prev":
			s.LinkPrev = extractTrimText(href)
		case "next":
			s.LinkNext = extractTrimText(href)
		}
	})
	doc.Find("script[type=\"application/ld+json\"]").Each(func(_ int, sel *goquery.Selection) {
		var ld vo.LinkedData
		if err := json.Unmarshal([]byte(sel.Text()), &ld); err != nil {
			attrs := []any{"error", err}
			if doc.Url != nil {
				attrs = append(attrs, "url", doc.Url.String())
			}
			slog.Debug("skipping invalid JSON-LD", attrs...)
			return
		}
		s.LinkedData = append(s.LinkedData, ld)
	})
	doc.Find("h1, h2, h3, h4, h5, h6").Each(func(_ int, sel *goquery.Selection) {
		s.Headings = append(s.Headings, vo.Heading{
			Level: headingLevels[sel.Get(0).Data],
			Text:  extractTrimText(sel.Text()),
		})
	})
	return s
}

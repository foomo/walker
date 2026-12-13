package reports

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
)

func normalizeCanonical(target, canonical string) string {
	if canonical == "" {
		return ""
	}
	targetURL, err := url.Parse(target)
	if err != nil {
		return ""
	}
	canonicalURL, err := url.Parse(canonical)
	if err != nil {
		return ""
	}

	if canonicalURL.Scheme != "" {
		return canonical
	}
	normalized := targetURL.Scheme + "://" + targetURL.Host
	port := targetURL.Port()
	if port != "" {
		normalized += ":" + port
	}
	normalized += canonical
	return normalized
}

func reportSEO(p printer, s selection) {
	h1s := duplications{}
	titles := duplications{}
	descriptions := duplications{}
	missingTitles := uniqueList{}
	missingH1 := uniqueList{}
	emptyH1 := uniqueList{}
	missingDescriptions := uniqueList{}
	p.header("SEO duplications")
	for _, r := range s.results {
		if r.Code != http.StatusOK {
			continue
		}
		finalURL := getFinalURLForScrapeResult(r)
		normalizedCanonical := normalizeCanonical(r.TargetURL, r.Structure.Canonical)
		if normalizedCanonical != finalURL {
			continue
		}
		if strings.Contains(r.ContentType, "html") {
			foundH1 := false
			if r.Structure.Description != "" {
				descriptions.add(r.Structure.Description, finalURL)
			} else {
				missingDescriptions.add(finalURL)
			}
			for _, heading := range r.Structure.Headings {
				if r.Structure.Title == "" {
					missingTitles.add(finalURL)
				} else {
					titles.add(r.Structure.Title, finalURL)
				}
				if heading.Level == 1 {
					if strings.TrimSpace(heading.Text) != "" {
						h1s.add(heading.Text, finalURL)
					} else {
						emptyH1.add(finalURL)
					}
					foundH1 = true
				}
			}
			if !foundH1 {
				missingH1.add(finalURL)
			}
		}
	}
	printDuplicates := func(title string, d duplications) {
		if len(d) > 0 {
			p.header(title)
			d.print(p)
		}
	}
	printDuplicates("duplicate h1", h1s)
	printDuplicates("duplicate titles", titles)
	printDuplicates("duplicate descriptions", descriptions)

	printList := func(name string, list []string) {
		if len(list) > 0 {
			p.header(name)
			slices.Sort(list)
			for _, l := range list {
				p.line("\t", l)
			}
		}
	}
	printList("missing titles", missingTitles)
	printList("missing descriptions", missingDescriptions)
	printList("missing h1", missingH1)
	printList("empty h1", emptyH1)
}

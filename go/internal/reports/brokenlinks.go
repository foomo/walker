package reports

import (
	"maps"
	"net/http"
	"slices"
)

func reportBrokenLinks(p printer, s selection) {
	p.header("broken links")
	broken := map[string][]string{}
	// collect 404s
	for _, res := range s.results {
		if res.Code == http.StatusNotFound {
			broken[res.TargetURL] = []string{}
		}
	}
	// see where they link from
	for _, res := range s.results {
		for l := range res.NormalizedLinks {
			if _, ok := broken[l]; ok {
				broken[l] = append(broken[l], res.TargetURL)
			}
		}
	}
	// spit it out
	for _, brokenURL := range slices.Sorted(maps.Keys(broken)) {
		linkedFrom := broken[brokenURL]
		slices.Sort(linkedFrom)
		p.line(brokenURL, " (", len(linkedFrom), "):")
		for i, from := range linkedFrom {
			if i > 19 {
				p.line("\t...")
				break
			}
			p.line("\t", from)
		}
	}
}

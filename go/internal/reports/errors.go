package reports

import (
	"maps"
	"slices"
)

func reportErrors(p printer, s selection) {
	p.header("errors")
	urlsByCode := map[int][]string{}
	for _, res := range s.results {
		if res.Code >= 400 {
			urlsByCode[res.Code] = append(urlsByCode[res.Code], res.TargetURL)
		}
	}
	for _, code := range slices.Sorted(maps.Keys(urlsByCode)) {
		p.line(code, ":")
		urls := urlsByCode[code]
		slices.Sort(urls)
		for _, url := range urls {
			p.line("\t", url)
		}
	}
}

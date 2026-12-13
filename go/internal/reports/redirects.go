package reports

import (
	"maps"
	"slices"
	"strings"
)

func reportRedirects(p printer, s selection) {
	p.header("redirects")
	redirects := map[int]map[string][]string{}
	for _, r := range s.results {
		code := 0
		for _, red := range r.Redirects {
			code = max(code, red.Code)
		}
		if code == 0 {
			continue
		}
		if redirects[code] == nil {
			redirects[code] = map[string][]string{}
		}
		for _, red := range r.Redirects {
			redirects[code][r.TargetURL] = append(redirects[code][r.TargetURL], red.URL)
		}
	}
	for _, code := range slices.Sorted(maps.Keys(redirects)) {
		p.line(code)
		redirectMap := redirects[code]
		for _, targetURL := range slices.Sorted(maps.Keys(redirectMap)) {
			p.line("\t", targetURL, " => ", strings.Join(redirectMap[targetURL], " => "))
		}
	}
}

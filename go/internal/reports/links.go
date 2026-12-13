package reports

import "slices"

func reportLinks(p printer, s selection) {
	p.header("links", len(s.status.Results))
	for _, res := range s.results {
		p.line(res.TargetURL)
		links := []string{}
		for _, r := range s.status.Results {
			if _, ok := r.NormalizedLinks[res.TargetURL]; ok {
				links = append(links, r.TargetURL)
			}
		}
		slices.Sort(links)
		for _, l := range links {
			p.line("\t", l)
		}
	}
}

package reports

func reportShape(p printer, s selection) {
	if s.filtered {
		p.header("filtered results")
	} else {
		p.header("results", len(s.status.Results))
	}
	for _, res := range s.results {
		if res.ValidationReport == nil {
			p.line("no validation report for:", res.TargetURL, res.ValidationError)
			continue
		}
		p.line("validation report for:", res.TargetURL)
		res.ValidationReport.Print(p.w)
	}
}

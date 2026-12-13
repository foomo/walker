package reports

func reportValidations(p printer, s selection) {
	p.header("validations")
	for _, r := range s.results {
		if len(r.Validations) > 0 {
			p.line(r.TargetURL)
			for _, v := range r.Validations {
				p.line("\t", v.Group, v.Level, v.Message)
			}
		}
	}
}

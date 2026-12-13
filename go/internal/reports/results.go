package reports

import "gopkg.in/yaml.v3"

func reportResults(p printer, s selection) {
	p.header("results", len(s.status.Results))
	for _, res := range s.results {
		yamlBytes, err := yaml.Marshal(res)
		if err != nil {
			p.line("could not print", res, err)
			continue
		}
		p.line(string(yamlBytes))
	}
}

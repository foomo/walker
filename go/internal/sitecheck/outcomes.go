package sitecheck

import (
	"slices"

	"github.com/foomo/walker/go/internal/vo"
)

// outcomes are by the page or probe a rule ran on
type outcomes map[string]Outcome

func (o outcomes) ran(subject, rule string) {
	out := o[subject]
	if !slices.Contains(out.Ran, rule) {
		out.Ran = append(out.Ran, rule)
		o[subject] = out
	}
}

func (o outcomes) fail(subject string, f vo.CheckFinding) {
	o.ran(subject, f.Rule)
	out := o[subject]
	out.Findings = append(out.Findings, f)
	o[subject] = out
}

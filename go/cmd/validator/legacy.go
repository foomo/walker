package main

import (
	"fmt"

	"github.com/foomo/walker/go/internal/ci"
	"github.com/foomo/walker/go/internal/semanticshape"
)

// legacy is the original form: one page, the group given, the report printed
func (c *cli) legacy(shapeRoot, group, target string) int {
	root, err := semanticshape.LoadRoot(shapeRoot)
	if err != nil {
		c.log.Error("could not load the shape root", "root", shapeRoot)
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	res := ci.ValidatePages(root, []string{target}, ci.ValidateOptions{Group: group})[0]
	if res.State != ci.StateValidated {
		c.log.Error("could not validate", "target", target, "error", res.Reason)
		return 2
	}
	res.Report.Print(c.stdout)
	if res.Report.Count(semanticshape.SeverityError) > 0 {
		return 3
	}
	return 0
}

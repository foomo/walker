package main

import (
	"context"
	"errors"

	"github.com/foomo/walker/go/internal/ci"
	"github.com/foomo/walker/go/internal/semanticshape"
)

// legacy is the original form: one page, the group given, the report printed
func (c *cli) legacy(ctx context.Context, shapeRoot, group, target string) error {
	root, err := loadShapeRoot(shapeRoot)
	if err != nil {
		return err
	}
	res := ci.ValidatePages(ctx, root, []string{target}, ci.ValidateOptions{Group: group})[0]
	if res.State != ci.StateValidated {
		return &exitError{code: exitRun, err: errors.New(res.Reason), msg: "could not validate", attrs: []any{"target", target}}
	}
	res.Report.Print(c.stdout)
	if res.Report.Count(semanticshape.SeverityError) > 0 {
		return &exitError{code: exitPolicy}
	}
	return nil
}

package ci

import (
	"io"
	"strings"
)

func FormatText(w io.Writer, run Run) error {
	out := &errWriter{w: w}
	for _, r := range run.Results {
		out.printf("%s\n", r.URL)
		switch r.State {
		case StateValidated:
			if r.Report != nil {
				r.Report.Print(out)
			}
			if reasons := run.Policy.Breaks(r); len(reasons) > 0 {
				out.printf("failed: %s\n", strings.Join(reasons, ", "))
			}
		case StateSkipped:
			out.printf("skipped: %s\n", r.Reason)
		case StateError:
			out.printf("error: %s\n", r.Reason)
		}
		out.printf("\n")
	}
	for _, problem := range run.Problems() {
		out.printf("%s\n", problem)
	}
	s := run.Summary()
	out.printf("pages %d, validated %d, skipped %d, errors %d, failed %d\n", s.Pages, s.Validated, s.Skipped, s.Errors, s.Failed)
	return out.err
}

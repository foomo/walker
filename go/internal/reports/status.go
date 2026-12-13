package reports

import (
	"io"
	"slices"
	"strings"

	"github.com/foomo/walker/go/internal/vo"
)

// PrintStatus writes the plain text status page of a walker: speed, cycle,
// summary, the pages being scraped, errors and dead links
func PrintStatus(writer io.Writer, status vo.Status) {
	p := printer{w: writer, rule: strings.Repeat("-", 72)}

	p.header(
		"Status: ",
		" jobs: ", len(status.Jobs),
		", results: ", len(status.Results),
		", current scapespeed: ", status.ScrapeSpeed, "requests/s",
		",average scrape speed:", status.ScrapeSpeedAverage, "requests/s",
	)
	p.header(
		" scrape window: ", status.ScrapeWindowRequests, status.ScrapeWindowSeconds,
		", scapespeed: ", status.ScrapeSpeed, "requests/s",
	)
	p.header(
		" scrape average: ", status.ScrapeTotalRequests, status.ScrapeTotalSeconds,
		", scapespeed: ", status.ScrapeSpeedAverage, "requests/s",
	)

	switch {
	case status.Running && !status.CycleDeadline.IsZero():
		p.header(" cycle: running since", status.Started, ", deadline", status.CycleDeadline)
	case status.Running:
		p.header(" cycle: running since", status.Started)
	case !status.Completed.IsZero() && !status.NextCycle.IsZero():
		p.header(" cycle: completed at", status.Completed, "in", status.Completed.Sub(status.Started), ", waiting for next cycle at", status.NextCycle)
	case !status.Completed.IsZero():
		p.header(" cycle: completed at", status.Completed, "in", status.Completed.Sub(status.Started))
	}

	summaryBody(newPrinter(writer), selectResults(status, nil))

	p.header("currently scanning")
	for targetURL, active := range status.Jobs {
		if active {
			p.line(targetURL)
		}
	}

	var notFound, failed []string
	for targetURL, result := range status.Results {
		switch {
		case result.Code == 404:
			notFound = append(notFound, targetURL)
		case result.Code >= 500, result.Code == 0:
			failed = append(failed, targetURL)
		}
	}
	slices.Sort(failed)
	slices.Sort(notFound)

	p.header("bad errors")
	for _, targetURL := range failed {
		result := status.Results[targetURL]
		p.line(result.Code, result.Status, result.TargetURL, result.Error)
	}
	p.header("dead links")
	for _, targetURL := range notFound {
		p.line(targetURL)
	}
}

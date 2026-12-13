package reports

import (
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/foomo/walker/go/internal/vo"
)

type scrapeResultFilter func(res vo.ScrapeResult) bool

// selection is a scrape and the results of it that a request asked for
type selection struct {
	status   vo.Status
	results  map[string]vo.ScrapeResult
	filtered bool
}

func selectResults(status vo.Status, filter scrapeResultFilter) selection {
	if filter == nil {
		return selection{status: status, results: status.Results}
	}
	results := map[string]vo.ScrapeResult{}
	for targetURL, res := range status.Results {
		if filter(res) {
			results[targetURL] = res
		}
	}
	return selection{status: status, results: results, filtered: true}
}

// printer writes the lines of a report, rule is the line under a header
type printer struct {
	w    io.Writer
	rule string
}

func newPrinter(w io.Writer) printer {
	return printer{w: w, rule: strings.Repeat("-", 77)}
}

func (p printer) line(a ...any) {
	fmt.Fprintln(p.w, a...)
}

func (p printer) header(a ...any) {
	p.line()
	p.line(a...)
	p.line(p.rule)
}

type reporter func(p printer, s selection)

type route struct {
	Path  string
	Title string
	run   reporter
}

// routes are the reports in the order of the menu
var routes = []route{
	{"summary", "summary of status codes and performance overview", reportSummary},
	{"results", "all plain results (this can be a very long doc)", reportResults},
	{"list", "list of all jobs / results", reportList},
	{"highscore", "highscore - all results sorted by request duration", reportHighscore},
	{"broken-links", "broken links", reportBrokenLinks},
	{"seo", "seo", reportSEO},
	{"redirects", "redirects", reportRedirects},
	{"shape", "shape", reportShape},
	{"validations", "validations", reportValidations},
	{"errors", "errors - calls that returned error status codes", reportErrors},
	{"links", "links where are pages being linked from", reportLinks},
}

var menu = template.Must(template.New("menu").Parse(`
	<p>Walker standard report handler menu</p>
	<ul>{{range .Routes}}
		<li><a href="{{$.BasePath}}/{{.Path}}">{{.Title}}</a></li>{{end}}
	</ul>
	<p>query parameters</p>
	<table>
		<tr>
			<td>url parameter</td>
			<td>function</td>
			<td>examples</td>
		</tr>
		<tr>
			<td>status</td>
			<td>show only given statuses in given order</td>
			<td>?status=complete,running</td>
		</tr>
		<tr>
			<td>url</td>
			<td>filter only for that one url</td>
			<td>?url=http...</td>
		</tr>
		<tr>
			<td>prefix</td>
			<td>filter all urls with given prefix</td>
			<td>?prefix=http...</td>
		</tr>
	</table>
	`))

func GetReportHandlerMenuHTML(basePath string) string {
	var html strings.Builder
	err := menu.Execute(&html, struct {
		BasePath string
		Routes   []route
	}{basePath, routes})
	if err != nil {
		slog.Error("could not render the report menu", "error", err)
	}
	return html.String()
}

func GetReportHandler(basePath string) func(
	w http.ResponseWriter, r *http.Request,
	completeStatus, runningStatus *vo.Status,
) {
	return func(
		w http.ResponseWriter, r *http.Request,
		completeStatus, runningStatus *vo.Status,
	) {
		path := strings.TrimPrefix(r.URL.Path, basePath+"/")
		slog.Debug("handling report", "path", path)
		i := slices.IndexFunc(routes, func(rt route) bool {
			return strings.HasPrefix(path, rt.Path)
		})
		if i < 0 {
			http.NotFound(w, r)
			return
		}
		query := r.URL.Query()
		var filter scrapeResultFilter
		if url := query.Get("url"); url != "" {
			filter = func(res vo.ScrapeResult) bool {
				return res.TargetURL == url
			}
		}
		if prefix := query.Get("prefix"); prefix != "" {
			filter = func(res vo.ScrapeResult) bool {
				return strings.HasPrefix(res.TargetURL, prefix)
			}
		}

		statuses := []string{}
		for rawStatus := range strings.SplitSeq(query.Get("status"), ",") {
			rawStatus = strings.Trim(rawStatus, " \t\n")
			switch rawStatus {
			case statusComplete, statusRunning:
				statuses = append(statuses, rawStatus)
			}
		}
		if len(statuses) == 0 {
			statuses = []string{statusRunning, statusComplete}
		}
		report(routes[i].run, w, filter, statuses, completeStatus, runningStatus)
	}
}

const (
	statusRunning  = "running"
	statusComplete = "complete"
)

func report(
	run reporter, w io.Writer, filter scrapeResultFilter,
	statuses []string, completeStatus, runningStatus *vo.Status,
) {
	p := newPrinter(w)
	for _, statusName := range statuses {
		var status *vo.Status
		switch statusName {
		case statusRunning:
			status = runningStatus
		case statusComplete:
			status = completeStatus
		}
		if status != nil {
			p.line("STATUS", statusName)
			p.line(strings.Repeat("=", 77))
			printCycle(p, *status)
			run(p, selectResults(*status, filter))
			p.line()
			p.line()
			continue
		}
		switch {
		case statusName == statusRunning && completeStatus != nil:
			p.line("STATUS", statusName, "- no scrape cycle running, last cycle completed at", completeStatus.Completed.Format(time.RFC3339))
		case statusName == statusRunning:
			p.line("STATUS", statusName, "- no scrape cycle running")
		default:
			p.line("STATUS", statusName, "- no scrape cycle has completed yet")
		}
		if statusName == statusRunning && completeStatus != nil && !completeStatus.NextCycle.IsZero() {
			p.line("next cycle at", completeStatus.NextCycle.Format(time.RFC3339))
		}
		p.line()
	}
}

func printCycle(p printer, status vo.Status) {
	if status.Started.IsZero() {
		return
	}
	if status.Running {
		p.line("cycle started at", status.Started.Format(time.RFC3339), "running for", time.Since(status.Started).Round(time.Second))
	} else {
		p.line("cycle started at", status.Started.Format(time.RFC3339), "completed at", status.Completed.Format(time.RFC3339), "took", status.Completed.Sub(status.Started).Round(time.Second))
	}
	if !status.CycleDeadline.IsZero() {
		p.line("scheduled", status.CycleStart.Format(time.RFC3339), "deadline", status.CycleDeadline.Format(time.RFC3339))
	}
}

type duplications map[string][]string

func (d duplications) add(value, url string) {
	if slices.Contains(d[value], url) {
		return
	}
	d[value] = append(d[value], url)
}

func (d duplications) print(p printer) {
	for _, value := range slices.Sorted(maps.Keys(d)) {
		urls := d[value]
		slices.Sort(urls)
		if len(urls) > 1 {
			p.line(value)
			for _, url := range urls {
				p.line("\t", url)
			}
		}
	}
}

type uniqueList []string

func (ul *uniqueList) add(v string) {
	if slices.Contains(*ul, v) {
		return
	}
	*ul = append(*ul, v)
}

func getFinalURLForScrapeResult(r vo.ScrapeResult) string {
	finalURL := r.TargetURL
	if len(r.Redirects) > 0 {
		finalURL = r.Redirects[len(r.Redirects)-1].URL
	}
	return finalURL
}

func reportList(p printer, s selection) {
	p.header("results", len(s.status.Results))
	results := make([]string, 0, len(s.results))
	for _, res := range s.results {
		results = append(results, strconv.Itoa(res.Code)+" "+res.TargetURL)
	}
	slices.Sort(results)
	for i, r := range results {
		p.line(i, r)
	}
	p.header("open jobs")
	jobs := []string{}
	for url, active := range s.status.Jobs {
		if !active {
			jobs = append(jobs, url)
		}
	}
	slices.Sort(jobs)
	for i, url := range jobs {
		p.line(i, url)
	}
}

func reportSummary(p printer, s selection) {
	p.header("summary")
	summaryBody(p, s)
}

// summaryBody counts the status codes of the selected results, the
// performance buckets are those of the whole scrape
func summaryBody(p printer, s selection) {
	p.header("status codes")
	statusMap := map[int]int{}
	for _, r := range s.results {
		statusMap[r.Code]++
	}
	for _, code := range slices.Sorted(maps.Keys(statusMap)) {
		p.line(code, statusMap[code])
	}
	p.header("performance buckets")
	groupedBucketListStatus(p.w, s.status.Results)
}

func groupedBucketListStatus(
	writer io.Writer,
	results map[string]vo.ScrapeResult,
) {
	p := newPrinter(writer)
	for _, group := range vo.Performance(results) {
		p.line("group: " + group.Group)
		for _, bucket := range group.Buckets {
			p.line(
				bucket.Pages,
				"\t",
				math.Round(float64(bucket.Pages)/float64(group.Pages)*100),
				"%\t(", bucket.From, "=>", bucket.To, ")",
				bucket.Name,
			)
		}
		p.line("p50", group.P50, "p90", group.P90, "max", group.Max)
	}
	var first, last time.Time
	for _, r := range results {
		if first.IsZero() || r.Time.Before(first) {
			first = r.Time
		}
		if r.Time.After(last) {
			last = r.Time
		}
	}
	if !first.IsZero() {
		p.line("=>", first, "-", last)
	}
}

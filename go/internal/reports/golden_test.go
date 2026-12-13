package reports

import (
	"bytes"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var update = flag.Bool("update", false, "rewrite the golden reports in testdata")

func goldenStatus() *vo.Status {
	started := time.Date(2026, time.October, 10, 14, 0, 0, 0, time.UTC)
	html := "text/html; charset=utf-8"
	page := func(path string, code int, ms int, title, h1 string, links ...string) vo.ScrapeResult {
		r := vo.ScrapeResult{
			TargetURL:       "http://example.com" + path,
			Code:            code,
			Status:          http.StatusText(code),
			ContentType:     html,
			Group:           "page",
			Duration:        time.Duration(ms) * time.Millisecond,
			Time:            started.Add(time.Duration(ms) * time.Second),
			NormalizedLinks: vo.LinkList{},
			Structure: vo.Structure{
				Title:       title,
				Description: "about " + title,
				Canonical:   path,
				Headings:    []vo.Heading{{Level: 1, Text: h1}, {Level: 2, Text: "more"}},
			},
		}
		for _, l := range links {
			r.NormalizedLinks["http://example.com"+l]++
		}
		return r
	}
	results := map[string]vo.ScrapeResult{}
	add := func(r vo.ScrapeResult) { results[r.TargetURL] = r }
	add(page("/", 200, 40, "Home", "Welcome", "/shop", "/shop/a", "/gone", "/old"))
	add(page("/shop", 200, 120, "Shop", "Shop", "/", "/shop/a", "/shop/b", "/gone"))
	add(page("/shop/a", 200, 260, "Product", "Product", "/shop", "/broken"))
	add(page("/shop/b", 200, 700, "Product", "", "/shop"))
	add(page("/gone", 404, 15, "Not found", "Not found"))
	add(page("/broken", 500, 3500, "Error", "Error"))

	noTitle := page("/shop/c", 200, 90, "", "Welcome", "/")
	noTitle.Structure.Description = ""
	noTitle.Validations = vo.Validations{{Level: vo.ValidationLevelWarning, Group: "seo", Message: "no title"}}
	add(noTitle)

	redirected := page("/old", 200, 310, "Home", "Welcome")
	redirected.Redirects = []vo.Redirect{{Code: 301, URL: "http://example.com/older"}, {Code: 302, URL: "http://example.com/"}}
	redirected.Structure.Canonical = "http://example.com/"
	add(redirected)

	add(vo.ScrapeResult{
		TargetURL:       "http://example.com/shop/timeout",
		Error:           "context deadline exceeded",
		Group:           "default",
		ValidationError: "no shape",
		Duration:        10 * time.Second,
		Time:            started.Add(time.Hour),
	})
	return &vo.Status{
		Results: results,
		Jobs: map[string]bool{
			"http://example.com/shop/d": true,
			"http://example.com/shop/e": false,
			"http://example.com/shop/f": false,
		},
		ScrapeSpeed:          1.5,
		ScrapeSpeedAverage:   2.25,
		ScrapeWindowRequests: 9,
		ScrapeWindowSeconds:  6,
		ScrapeTotalRequests:  9,
		ScrapeTotalSeconds:   4,
		Started:              started,
		Completed:            started.Add(10 * time.Minute),
		CycleStart:           started,
		CycleDeadline:        started.Add(time.Hour),
		NextCycle:            started.Add(time.Hour),
		Paths:                []string{"/"},
	}
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	file := filepath.Join("testdata", name+".golden")
	if *update {
		require.NoError(t, os.WriteFile(file, []byte(got), 0o644))
		return
	}
	want, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.Equal(t, string(want), got)
}

func sortedLines(s string) string {
	lines := strings.SplitAfter(s, "\n")
	slices.Sort(lines)
	return strings.Join(lines, "")
}

func getReport(t *testing.T, target string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	GetReportHandler("/reports")(rec, httptest.NewRequest(http.MethodGet, target, nil), goldenStatus(), nil)
	require.Equal(t, http.StatusOK, rec.Code, target)
	return rec.Body.String()
}

func TestReportsGolden(t *testing.T) {
	queries := map[string]string{
		"all":    "",
		"prefix": "?prefix=http://example.com/shop",
		"url":    "?url=http://example.com/shop/a",
	}
	for _, route := range []struct {
		path string
		// unordered reports print their pages in map order
		unordered bool
	}{
		{"summary", false},
		{"list", false},
		{"highscore", false},
		{"broken-links", false},
		{"seo", false},
		{"redirects", false},
		{"errors", false},
		{"shape", true},
		{"validations", true},
		{"links", true},
	} {
		for name, query := range queries {
			if name != "all" && (route.path == "list" || route.path == "highscore") {
				// see TestReportFiltered
				continue
			}
			t.Run(route.path+"-"+name, func(t *testing.T) {
				got := getReport(t, "/reports/"+route.path+query)
				if route.unordered {
					got = sortedLines(got)
				}
				golden(t, route.path+"-"+name, got)
			})
		}
	}
}

func TestReportResults(t *testing.T) {
	out := getReport(t, "/reports/results?url=http://example.com/shop/a")
	assert.Contains(t, out, "\nresults 9\n")
	assert.Equal(t, 1, strings.Count(out, "targeturl: "))
	assert.Contains(t, out, "targeturl: http://example.com/shop/a\n")
	assert.Equal(t, 9, strings.Count(getReport(t, "/reports/results"), "targeturl: "))
}

func TestReportFiltered(t *testing.T) {
	list := getReport(t, "/reports/list?url=http://example.com/shop/a&status=complete")
	assert.Contains(t, list, "\nresults 9\n")
	assert.NotContains(t, list, "\n0 \n", "a result the filter drops must not leave an empty line")
	assert.Contains(t, list, "-\n0 200 http://example.com/shop/a\n\nopen jobs\n")

	highscore := getReport(t, "/reports/highscore?prefix=http://example.com/shop/&status=complete")
	assert.NotContains(t, highscore, " 0  0s\n", "a result the filter drops must not leave an empty score")
	assert.Contains(t, highscore, "\n0 200 http://example.com/shop/c 90ms\n1 200 http://example.com/shop/a 260ms\n2 200 http://example.com/shop/b 700ms\n3 0 http://example.com/shop/timeout 10s\n")
}

func TestReportRouting(t *testing.T) {
	handler := GetReportHandler("/reports")
	for target, code := range map[string]int{
		"/reports/summary":        http.StatusOK,
		"/reports/summary/":       http.StatusOK,
		"/reports/broken-links":   http.StatusOK,
		"/reports/nope":           http.StatusNotFound,
		"/reports":                http.StatusNotFound,
		"/reports/":               http.StatusNotFound,
		"/reports/list?status=x":  http.StatusOK,
		"/elsewhere/reports/list": http.StatusNotFound,
	} {
		rec := httptest.NewRecorder()
		handler(rec, httptest.NewRequest(http.MethodGet, target, nil), goldenStatus(), nil)
		assert.Equal(t, code, rec.Code, target)
	}

	out := getReport(t, "/reports/list?status=complete,%20running")
	assert.Less(t, strings.Index(out, "STATUS complete"), strings.Index(out, "STATUS running"), "statuses in the given order")
}

func TestReportMenu(t *testing.T) {
	golden(t, "menu", GetReportHandlerMenuHTML("/reports"))
}

func TestPrintStatusGolden(t *testing.T) {
	buf := &bytes.Buffer{}
	PrintStatus(buf, *goldenStatus())
	golden(t, "status", buf.String())
}

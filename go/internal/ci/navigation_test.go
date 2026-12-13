package ci

import (
	"fmt"
	"net/http"
	"sort"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type navShop struct {
	*http.ServeMux
	mu    sync.Mutex
	hits  map[string]int
	agent map[string]string
}

func newNavShop(nav string, targets map[string]http.HandlerFunc) *navShop {
	shop := &navShop{ServeMux: http.NewServeMux(), hits: map[string]int{}, agent: map[string]string{}}
	shop.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<html><body><nav>%s</nav></body></html>", nav)
	})
	for path, h := range targets {
		shop.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			shop.mu.Lock()
			shop.hits[r.URL.Path]++
			shop.agent[r.URL.Path] = r.UserAgent()
			shop.mu.Unlock()
			h(w, r)
		})
	}
	return shop
}

func htmlWithCanonical(canonical string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if canonical == "" {
			fmt.Fprint(w, "<html><head></head><body>x</body></html>")
			return
		}
		fmt.Fprintf(w, `<html><head><link rel="canonical" href="%s"></head><body>x</body></html>`, canonical)
	}
}

func findingURLs(r PageResult, rule string) []string {
	var out []string
	for _, f := range r.Checks {
		if f.Rule == rule {
			out = append(out, f.URL)
		}
	}
	sort.Strings(out)
	return out
}

func TestNavigationTargetsMustCanonicaliseToThemselves(t *testing.T) {
	shop := newNavShop(`<a href="/a">a</a><a href="/b">b</a><a href="/c">c</a><a href="/d">d</a><a href="/a">again</a>`, map[string]http.HandlerFunc{
		"/a": htmlWithCanonical("/a"),
		"/b": htmlWithCanonical("/other"),
		"/c": htmlWithCanonical(""),
		"/d": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/a", http.StatusMovedPermanently) },
	})
	srv := serve(t, shop)
	rules := loadChecks(t, "rules:\n  - {id: nav-canonical, type: subresource, select: ['nav a'], attr: href, check: canonical}\n")

	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/"}, ValidateOptions{Checks: rules})
	require.Len(t, results, 1)
	assert.Equal(t, []string{srv.URL + "/b", srv.URL + "/c", srv.URL + "/d"}, findingURLs(results[0], "nav-canonical"))
	assert.Contains(t, results[0].Ran, "nav-canonical")
	for _, f := range results[0].Checks {
		assert.Equal(t, srv.URL+"/", f.Source)
	}
	assert.Equal(t, map[string]int{"/a": 2, "/b": 1, "/c": 1, "/d": 1}, shop.hits, "a target is fetched once, the redirect target once more")
}

func robotsAnswer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}
}

const robotsRules = "rules:\n  - {id: nav-robots, type: robots, select: ['nav a']}\n"

func TestNavigationTargetsAgainstRobots(t *testing.T) {
	shop := newNavShop(`<a href="/open">o</a><a href="/private/x">p</a>`, map[string]http.HandlerFunc{
		"/robots.txt": robotsAnswer(200, "User-agent: *\nDisallow: /private\n"),
		"/open":       htmlWithCanonical("/open"),
		"/private/x":  htmlWithCanonical("/private/x"),
	})
	srv := serve(t, shop)

	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/"}, ValidateOptions{Agent: "nav-test", Checks: loadChecks(t, robotsRules)})
	require.Len(t, results, 1)
	assert.Equal(t, []string{srv.URL + "/private/x"}, findingURLs(results[0], "nav-robots"))
	assert.Contains(t, results[0].Ran, "nav-robots")
	assert.Equal(t, map[string]int{"/robots.txt": 1}, shop.hits, "robots.txt once, the links themselves are not requested")
	assert.Equal(t, "nav-test", shop.agent["/robots.txt"])
}

func TestNavigationRobotsThatCannotBeReadIsOneFindingPerHost(t *testing.T) {
	shop := newNavShop(`<a href="/a">a</a><a href="/b">b</a><a href="/c">c</a>`, map[string]http.HandlerFunc{
		"/robots.txt": robotsAnswer(503, "down"),
	})
	srv := serve(t, shop)

	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/"}, ValidateOptions{Checks: loadChecks(t, robotsRules)})
	require.Len(t, results, 1)
	assert.Equal(t, []string{srv.URL + "/robots.txt"}, findingURLs(results[0], "nav-robots"))
	assert.Contains(t, results[0].Checks[0].Message, "robots.txt could not be read")
	assert.Equal(t, srv.URL+"/", results[0].Checks[0].Source)
}

func TestNavigationRobotsMissingAllowsEverything(t *testing.T) {
	shop := newNavShop(`<a href="/a">a</a>`, map[string]http.HandlerFunc{
		"/robots.txt": robotsAnswer(404, "nope"),
	})
	srv := serve(t, shop)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/"}, ValidateOptions{Checks: loadChecks(t, robotsRules)})
	assert.Empty(t, results[0].Checks)
	assert.Contains(t, results[0].Ran, "nav-robots")
}

func brokenBody(contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte("<html>"))
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}
}

func TestNavigationBodyIsReadOnlyForHTMLAndItsErrorStaysWithTheCanonicalRule(t *testing.T) {
	shop := newNavShop(`<a href="/page">p</a><a href="/file">f</a>`, map[string]http.HandlerFunc{
		"/page": brokenBody("text/html"),
		"/file": brokenBody("application/pdf"),
	})
	srv := serve(t, shop)
	rules := loadChecks(t, `
rules:
  - {id: nav-status, type: subresource, select: ['nav a'], attr: href, check: status, expect: ['200']}
  - {id: nav-canonical, type: subresource, select: ['nav a'], attr: href, check: canonical}
`)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/"}, ValidateOptions{Checks: rules})
	require.Len(t, results, 1)
	assert.Empty(t, findingURLs(results[0], "nav-status"), "the status evidence is good, a broken body does not change it")
	assert.Equal(t, []string{srv.URL + "/page"}, findingURLs(results[0], "nav-canonical"), "only the html page is read, and its failure is reported")
}

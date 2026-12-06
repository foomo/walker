package sitecheck

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/foomo/walker/go/internal/vo"
)

// NetworkRequest is a request of the page load as Lighthouse recorded it,
// including the ones that scripts and tag managers added later.
type NetworkRequest struct {
	URL    string
	Status int
	// Cache is "none" for a response that came over the network, else the
	// cache that served it
	Cache string
	// Preload is true for a request that a link preload made
	Preload bool
}

func (r *Rule) requestIgnored(u string) bool { return ignored(u, r.Ignore) }

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func originOf(raw string) (origin string, host string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", "", false
	}
	return u.Scheme + "://" + u.Host, u.Host, true
}

// originAllowed says whether a request may go to the origin: an allow-origins
// entry with a scheme is the origin itself, any other a host glob (the port
// does not count, `*.example.com` does not cover `example.com`).
func (r *Rule) originAllowed(origin, host string) bool {
	var hosts []string
	for _, entry := range r.AllowOrigins {
		if strings.Contains(entry, "://") {
			if strings.EqualFold(strings.TrimRight(entry, "/"), origin) {
				return true
			}
			continue
		}
		hosts = append(hosts, entry)
	}
	return ownsHost(hosts, host)
}

// checkOrigins finds the origins the page load reached that allow-origins does
// not list, in any of the runs.
func (t PageTarget) checkOrigins(runs []Metrics) []vo.CheckFinding {
	type seen struct {
		count int
		first string
	}
	found := map[string]*seen{}
	for _, m := range runs {
		perRun := map[string]*seen{}
		for _, req := range m.Requests {
			origin, host, ok := originOf(req.URL)
			if !ok || t.rule.requestIgnored(req.URL) || t.rule.originAllowed(origin, host) {
				continue
			}
			if perRun[origin] == nil {
				perRun[origin] = &seen{first: req.URL}
			}
			perRun[origin].count++
		}
		for origin, s := range perRun {
			switch known := found[origin]; {
			case known == nil:
				found[origin] = s
			case s.count > known.count:
				known.count = s.count
			}
		}
	}
	origins := make([]string, 0, len(found))
	for origin := range found {
		origins = append(origins, origin)
	}
	sort.Strings(origins)
	var out []vo.CheckFinding
	for _, origin := range origins {
		s := found[origin]
		out = append(out, t.rule.finding(t.URL, "request to origin %s, which is not in allow-origins (%s, first %s)", origin, plural(s.count, "request", "requests"), s.first))
	}
	return out
}

// checkDuplicates finds the urls that were downloaded more than once in a run,
// as often as the rule's max-duplicate-downloads allows. A response from a
// cache is not a download.
func (t PageTarget) checkDuplicates(runs []Metrics) []vo.CheckFinding {
	most := map[string]int{}
	for _, m := range runs {
		counts := map[string]int{}
		for _, req := range m.Requests {
			if req.Cache == "none" && !t.rule.requestIgnored(req.URL) {
				counts[req.URL]++
			}
		}
		for u, n := range counts {
			if n > 1 {
				most[u] = max(most[u], n)
			}
		}
	}
	if len(most) <= *t.rule.MaxDuplicateDownloads {
		return nil
	}
	urls := make([]string, 0, len(most))
	for u := range most {
		urls = append(urls, u)
	}
	sort.Strings(urls)
	var out []vo.CheckFinding
	for _, u := range urls {
		out = append(out, t.rule.finding(t.URL, "%s was downloaded %d times", u, most[u]))
	}
	return out
}

var srcAttr = regexp.MustCompile(`(?:^|\s)src="([^"]*)"`)

// snippetSrc reads the src of the element Lighthouse shows. It holds the url the
// browser used (currentSrc), cut at 75 characters with a trailing …, which the
// second result reports.
func snippetSrc(snippet string) (src string, cut bool) {
	m := srcAttr.FindStringSubmatch(snippet)
	if m == nil {
		return "", false
	}
	src = html.UnescapeString(m[1])
	if strings.HasSuffix(src, "…") {
		return strings.TrimSuffix(src, "…"), true
	}
	return src, false
}

func trimFragment(u string) string {
	if i := strings.IndexByte(u, '#'); i >= 0 {
		return u[:i]
	}
	return u
}

// checkPreloaded asks that the LCP element of every run is an image whose url a
// link preload fetched.
func (t PageTarget) checkPreloaded(runs []Metrics) []vo.CheckFinding {
	var out []vo.CheckFinding
	reported := map[string]bool{}
	add := func(format string, args ...any) {
		msg := fmt.Sprintf(format, args...)
		if !reported[msg] {
			reported[msg] = true
			out = append(out, t.rule.finding(t.URL, "%s", msg))
		}
	}
	for _, m := range runs {
		el := m.LCPElement
		if el == nil {
			continue
		}
		src, cut := snippetSrc(el.Snippet)
		if src == "" {
			add("LCP element %s has no src, it is not an image that a preload can serve", el.Selector)
			continue
		}
		var preloaded []string
		matched := false
		for _, req := range m.Requests {
			if !req.Preload {
				continue
			}
			preloaded = append(preloaded, req.URL)
			if cut && strings.HasPrefix(req.URL, src) || !cut && trimFragment(req.URL) == trimFragment(src) {
				matched = true
			}
		}
		if matched {
			continue
		}
		listed := "nothing is preloaded"
		if len(preloaded) > 0 {
			sort.Strings(preloaded)
			listed = "preloaded: " + strings.Join(preloaded, ", ")
		}
		shown := src
		if cut {
			shown += "…"
		}
		add("LCP image %s is not preloaded (%s)", shown, listed)
	}
	return out
}

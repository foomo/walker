package sitecheck

import (
	"net/url"
	"slices"
	"sort"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
)

type queryPair struct{ key, raw string }

// queryPairs splits a raw query into its parameters in the order given,
// keeping their spelling.
func queryPairs(rawQuery string) []queryPair {
	var out []queryPair
	for _, part := range strings.Split(rawQuery, "&") {
		if part == "" {
			continue
		}
		name, _, _ := strings.Cut(part, "=")
		key, err := url.QueryUnescape(name)
		if err != nil {
			key = name
		}
		out = append(out, queryPair{key, part})
	}
	return out
}

func joinPairs(pairs []queryPair) string {
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = p.raw
	}
	return strings.Join(parts, "&")
}

// cleanQuery is the query of a page url without the parameters outside allow,
// sorted by name unless asGiven; repeated keys keep their order.
func cleanQuery(rawQuery string, allow []string, asGiven bool) []queryPair {
	var kept []queryPair
	for _, p := range queryPairs(rawQuery) {
		if slices.Contains(allow, p.key) {
			kept = append(kept, p)
		}
	}
	if !asGiven {
		sort.SliceStable(kept, func(i, j int) bool { return kept[i].key < kept[j].key })
	}
	return kept
}

// checkCanonicalOf judges the canonical link of a page against the one its
// url implies: the url with every parameter outside allow-params dropped.
func (rule *Rule) checkCanonicalOf(doc *goquery.Document, pageURL *url.URL) []vo.CheckFinding {
	page := pageURL.String()
	var hrefs []string
	doc.Find("link[rel=canonical]").Each(func(_ int, s *goquery.Selection) {
		href, _ := s.Attr("href")
		hrefs = append(hrefs, strings.TrimSpace(href))
	})
	if len(hrefs) == 0 || hrefs[0] == "" {
		return []vo.CheckFinding{rule.finding(page, "no canonical link")}
	}
	resolved := make([]*url.URL, 0, len(hrefs))
	for _, href := range hrefs {
		u, err := pageURL.Parse(href)
		if err != nil {
			return []vo.CheckFinding{rule.finding(page, "canonical link %q is not a url", href)}
		}
		resolved = append(resolved, u)
	}
	for _, u := range resolved[1:] {
		if !sameURL(u, resolved[0]) {
			return []vo.CheckFinding{rule.finding(page, "%d canonical links that disagree: %s and %s", len(resolved), resolved[0], u)}
		}
	}
	got := resolved[0]
	want := *pageURL
	want.Fragment, want.User = "", nil
	pairs := cleanQuery(pageURL.RawQuery, rule.AllowParams, rule.ParamOrder == "as-given")
	want.RawQuery = joinPairs(pairs)
	if rule.StripFragment && got.Fragment != "" {
		return []vo.CheckFinding{rule.finding(page, "canonical link %s has a fragment", got)}
	}
	if sameURL(got, &want) {
		return nil
	}
	if !sameURL(withoutQuery(got), withoutQuery(&want)) {
		return []vo.CheckFinding{rule.finding(page, "canonical link points to %s, want %s", got, &want)}
	}
	return rule.canonicalQueryFindings(page, got, &want, pairs)
}

func withoutQuery(u *url.URL) *url.URL {
	c := *u
	c.RawQuery, c.Fragment = "", ""
	return &c
}

func (rule *Rule) canonicalQueryFindings(page string, got, want *url.URL, wantPairs []queryPair) []vo.CheckFinding {
	gotPairs := queryPairs(got.RawQuery)
	var out []vo.CheckFinding
	for _, p := range gotPairs {
		if !slices.Contains(rule.AllowParams, p.key) {
			out = append(out, rule.finding(page, "canonical link keeps parameter %s, only %s are allowed: %s", p.key, allowedList(rule.AllowParams), got))
		}
	}
	for _, p := range wantPairs {
		if !slices.ContainsFunc(gotPairs, func(g queryPair) bool { return g.key == p.key }) {
			out = append(out, rule.finding(page, "canonical link drops parameter %s: %s, want %s", p.key, got, want))
		}
	}
	if len(out) > 0 {
		return slices.CompactFunc(out, func(a, b vo.CheckFinding) bool { return a.Message == b.Message })
	}
	gotSorted, wantSorted := slices.Clone(gotPairs), slices.Clone(wantPairs)
	byRaw := func(a, b queryPair) int { return strings.Compare(a.raw, b.raw) }
	slices.SortFunc(gotSorted, byRaw)
	slices.SortFunc(wantSorted, byRaw)
	if slices.Equal(gotSorted, wantSorted) {
		return []vo.CheckFinding{rule.finding(page, "canonical link has its parameters in the order %s, want %s", got.RawQuery, want.RawQuery)}
	}
	return []vo.CheckFinding{rule.finding(page, "canonical link points to %s, want %s", got, want)}
}

func allowedList(allow []string) string {
	if len(allow) == 0 {
		return "none"
	}
	return strings.Join(allow, ", ")
}

func lintCanonicalOf(rule *Rule, add func(string, string, ...any)) {
	switch rule.ParamOrder {
	case "", "sorted", "as-given":
	default:
		add("param-order", "param-order is sorted or as-given")
	}
	if len(rule.Sources) > 0 || len(rule.Select) > 0 {
		add("sources", "canonical-of reads link[rel=canonical], it takes no sources or select")
	}
}

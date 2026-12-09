package sitecheck

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"strings"

	"github.com/foomo/walker/go/internal/vo"
)

type sitemapEntry struct{ label, value string }

// parseSitemap reads the urls of a sitemap: the loc of every url or sitemap
// element and the href of the xhtml:link alternates. index is true for a
// sitemap index, whose locs are sitemaps.
func parseSitemap(body []byte) (entries []sitemapEntry, index bool, err error) {
	dec := xml.NewDecoder(bytes.NewReader(body))
	dec.Strict = false
	root := ""
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, false, err
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if root == "" {
			root = start.Name.Local
			if root != "urlset" && root != "sitemapindex" {
				return nil, false, errors.New("not a sitemap: the root element is " + root)
			}
			index = root == "sitemapindex"
		}
		switch start.Name.Local {
		case "loc":
			var text string
			if err := dec.DecodeElement(&text, &start); err != nil {
				return nil, false, err
			}
			entries = append(entries, sitemapEntry{"loc", strings.TrimSpace(text)})
		case "link":
			for _, a := range start.Attr {
				if a.Name.Local == "href" {
					entries = append(entries, sitemapEntry{"xhtml:link href", strings.TrimSpace(a.Value)})
				}
			}
		}
	}
	if root == "" {
		return nil, false, errors.New("not a sitemap: no xml root element")
	}
	return entries, index, nil
}

// SitemapFetcher loads a sitemap that an index points to.
type SitemapFetcher func(url string) ([]byte, error)

// maxSitemapDepth is how many levels of sitemap indexes a following rule
// descends: an index, its sitemaps, and an index inside those
const maxSitemapDepth = 2

// CheckSitemap runs the sitemap rules on the body of a sitemap fetched from
// loc. A rule whose `when` does not match loc does not run; the `when` of a rule
// picks the sitemaps it starts at. A rule with `follow` also applies to the
// sitemaps of an index, loaded with fetch (at most `sample` of them per index,
// 0 is all), which may be nil. A body that is no sitemap is a finding.
func (r *Rules) CheckSitemap(body []byte, loc *url.URL, fetch SitemapFetcher) Outcome {
	var out Outcome
	for i := range r.List {
		rule := &r.List[i]
		if rule.Type != "sitemap" || !r.active(rule) || !rule.When.matches(vo.Hop{URL: loc.String()}) {
			continue
		}
		out.Ran = append(out.Ran, rule.ID)
		rule.checkSitemapBody(body, loc, fetch, 0, &out)
	}
	return out
}

func (rule *Rule) checkSitemapBody(body []byte, loc *url.URL, fetch SitemapFetcher, depth int, out *Outcome) {
	entries, index, err := parseSitemap(body)
	if err != nil {
		out.Findings = append(out.Findings, rule.finding(loc.String(), "%v", err))
		return
	}
	var children []string
	listed := map[string]bool{}
	for _, e := range entries {
		if rule.Absolute {
			if u, err := url.Parse(e.value); err != nil || !u.IsAbs() {
				out.Findings = append(out.Findings, rule.finding(loc.String(), "%s=%s is not an absolute url", e.label, e.value))
			}
		}
		resolved, err := loc.Parse(e.value)
		if err != nil {
			continue
		}
		if e.label == "loc" {
			listed[urlKey(resolved)] = true
		}
		out.Findings = append(out.Findings, rule.checkURLValue(loc.String(), e.label, e.value, resolved)...)
		if index && e.label == "loc" {
			children = append(children, resolved.String())
		}
	}
	if depth == 0 && rule.requireList != nil {
		for _, want := range rule.requireList.urls(loc) {
			if !listed[urlKey(want)] {
				out.Findings = append(out.Findings, rule.finding(loc.String(), "%s from %s is not listed", want, rule.RequireFile))
			}
		}
	}
	if !rule.Follow || !index || fetch == nil || depth >= maxSitemapDepth {
		return
	}
	if rule.Sample > 0 && len(children) > rule.Sample {
		children = children[:rule.Sample]
	}
	for _, child := range children {
		childURL, err := url.Parse(child)
		if err != nil {
			continue
		}
		childBody, err := fetch(child)
		if err != nil {
			out.Findings = append(out.Findings, rule.finding(child, "sitemap not loaded: %v", err))
			continue
		}
		rule.checkSitemapBody(childBody, childURL, fetch, depth+1, out)
	}
}

// HasSitemapRules reports whether a sitemap rule is active, so a probe body is
// worth reading.
func (r *Rules) HasSitemapRules() bool {
	for i := range r.List {
		if r.List[i].Type == "sitemap" && r.active(&r.List[i]) {
			return true
		}
	}
	return false
}

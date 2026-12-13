package crawler

import (
	"net/url"
	"slices"
	"strings"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/temoto/robotstxt"
)

type linkLimitations struct {
	depth               int
	paging              bool
	ignoreAllQueries    bool
	ignorePathPrefixes  []string
	includePathPrefixes []string
	ignoreQueriesWith   []string
}

// NormalizeLink makes linkURL absolute with the scheme, host and user of
// baseURL and drops its fragment
func NormalizeLink(baseURL *url.URL, linkURL string) (*url.URL, error) {
	linkURL, _, _ = strings.Cut(linkURL, "#")
	link, err := url.Parse(linkURL)
	if err != nil {
		return nil, err
	}
	if link.Host == "" {
		link.Host = baseURL.Host
	}
	if link.Scheme == "" || link.Scheme == "//" {
		link.Scheme = baseURL.Scheme
	}
	if baseURL.User != nil {
		link.User = baseURL.User
	}
	return link, nil
}

func filterScrapeLinks(
	linkList vo.LinkList,
	baseURL *url.URL,
	linkNextNormalized string,
	linkPrevNormalized string,
	ll linkLimitations,
	robotsGroup *robotstxt.Group,
) map[string]int {
	links := map[string]int{}
	for linkURL := range linkList {
		link, err := NormalizeLink(baseURL, linkURL)
		if err != nil {
			continue
		}
		if ll.follows(link, baseURL, linkNextNormalized, linkPrevNormalized, robotsGroup) {
			links[link.String()]++
		}
	}
	return links
}

func (ll linkLimitations) follows(link, baseURL *url.URL, linkNextNormalized, linkPrevNormalized string, robotsGroup *robotstxt.Group) bool {
	if !ll.paging && (linkNextNormalized == link.String() || linkPrevNormalized == link.String()) {
		return false
	}
	if link.Host != baseURL.Host || link.Scheme != baseURL.Scheme {
		return false
	}
	if ll.depth > 0 && len(strings.Split(link.Path, "/"))-1 > ll.depth {
		return false
	}
	hasPathPrefix := func(prefix string) bool { return strings.HasPrefix(link.Path, prefix) }
	if slices.ContainsFunc(ll.ignorePathPrefixes, hasPathPrefix) {
		return false
	}
	if robotsGroup != nil && !robotsGroup.Test(link.Path) {
		return false
	}
	if query := link.Query(); len(query) > 0 {
		if ll.ignoreAllQueries || slices.ContainsFunc(ll.ignoreQueriesWith, query.Has) {
			return false
		}
	}
	return slices.ContainsFunc(ll.includePathPrefixes, hasPathPrefix)
}

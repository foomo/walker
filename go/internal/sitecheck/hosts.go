package sitecheck

import (
	"net"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
)

// HostsOf lists the https hosts a response and its page touch: every hop of the
// evidence and every subresource the page loads, not its links. Lower case,
// sorted, a port only when it is not 443. It is nil without active host rules:
// nothing would probe them. ev and doc may be nil.
func (r *Rules) HostsOf(ev *vo.ResponseEvidence, doc *goquery.Document, pageURL *url.URL) []string {
	if !r.HasHostRules() {
		return nil
	}
	set := map[string]bool{}
	add := func(u *url.URL) {
		if u.Scheme != "https" || u.Host == "" {
			return
		}
		set[strings.TrimSuffix(strings.ToLower(u.Host), ":443")] = true
	}
	if ev != nil {
		for _, h := range ev.Hops {
			if u, err := url.Parse(h.URL); err == nil {
				add(u)
			}
		}
	}
	if doc != nil && pageURL != nil {
		for _, ref := range subresources(doc) {
			if u, err := pageURL.Parse(ref.raw); err == nil {
				add(u)
			}
		}
	}
	if len(set) == 0 {
		return nil
	}
	hosts := make([]string, 0, len(set))
	for h := range set {
		hosts = append(hosts, h)
	}
	slices.Sort(hosts)
	return hosts
}

// OwnsHost reports whether host, with or without a port, matches one of the
// ownhosts globs. Only those are probed when they are found on a page.
func (r *Rules) OwnsHost(host string) bool {
	return ownsHost(r.OwnHosts, host)
}

func ownsHost(patterns []string, host string) bool {
	name := strings.ToLower(host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		name = strings.ToLower(h)
	}
	for _, pattern := range patterns {
		if ok, _ := path.Match(strings.ToLower(pattern), name); ok {
			return true
		}
	}
	return false
}

package sitecheck

import (
	"net/url"
	"strings"

	"github.com/foomo/walker/go/internal/vo"
)

type urlParts struct{ scheme, host, path, query string }

func (p urlParts) String() string {
	out := p.scheme + "://" + p.host + p.path
	if p.query != "" {
		out += "?" + p.query
	}
	return out
}

func splitURL(raw string) (urlParts, bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return urlParts{}, false
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	return urlParts{u.Scheme, u.Host, path, u.RawQuery}, true
}

// normalize applies the target to a requested url. The second result is false
// for a url that does not parse.
func (t *Target) normalize(raw string) (urlParts, bool) {
	p, ok := splitURL(raw)
	if !ok {
		return p, false
	}
	if t.Scheme != "" {
		p.scheme = t.Scheme
	}
	if t.Host != "" {
		p.host = t.Host
	}
	if t.LowercasePath {
		p.path = lowerOutsideEscapes(p.path)
	}
	if t.StripTrailingSlash && len(p.path) > 1 {
		p.path = strings.TrimSuffix(p.path, "/")
	}
	return p, true
}

func (t *Target) isCanonical(raw string) bool {
	start, ok := splitURL(raw)
	if !ok {
		return false
	}
	want, _ := t.normalize(raw)
	return start == want
}

// hostChanges says whether the target moves the url to another scheme or host.
func (t *Target) hostChanges(raw string) bool {
	p, ok := splitURL(raw)
	return ok && (t.Scheme != "" && p.scheme != t.Scheme || t.Host != "" && p.host != t.Host)
}

// lowerOutsideEscapes lowercases a path but leaves %XX escapes as they are, so
// the bytes of an encoded character stay what the request had.
func lowerOutsideEscapes(path string) string {
	b := []byte(path)
	for i := 0; i < len(b); i++ {
		if b[i] == '%' {
			i += 2
			continue
		}
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}

func (rule *Rule) checkTarget(ev vo.ResponseEvidence) []vo.CheckFinding {
	t := rule.Target
	start, end := ev.Hops[0], ev.Hops[len(ev.Hops)-1]
	want, ok := t.normalize(start.URL)
	if !ok {
		return nil
	}
	if t.PathMapping {
		return rule.checkHostFirst(ev, want)
	}
	if got, ok := splitURL(end.URL); !ok || got != want {
		return []vo.CheckFinding{rule.finding(start.URL, "ends on %s, want %s", end.URL, want)}
	}
	return nil
}

// checkHostFirst wants the first redirect of a url that is not on the target
// scheme and host to land on the url with every normalization applied and the
// path as requested. What happens after that is the path mapping.
func (rule *Rule) checkHostFirst(ev vo.ResponseEvidence, want urlParts) []vo.CheckFinding {
	start := ev.Hops[0]
	if !rule.Target.hostChanges(start.URL) {
		return nil
	}
	if len(ev.Hops) < 2 {
		return []vo.CheckFinding{rule.finding(start.URL, "not redirected, want %s", want)}
	}
	if got, ok := splitURL(ev.Hops[1].URL); !ok || got != want {
		return []vo.CheckFinding{rule.finding(start.URL, "first redirect goes to %s, host and scheme come first: want %s", ev.Hops[1].URL, want)}
	}
	return nil
}

// loopedURL returns the first url that the chain requests twice.
func loopedURL(hops []vo.Hop) string {
	seen := map[string]bool{}
	for _, h := range hops {
		if seen[h.URL] {
			return h.URL
		}
		seen[h.URL] = true
	}
	return ""
}

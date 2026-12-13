package sitecheck

import (
	"net/url"
	"strings"
)

// sameURL compares scheme, host, path and query; the fragment and userinfo are
// ignored. A bare host is the root path, a default port is no port, and escapes
// compare by their value (%c3 is %C3, %7E is ~).
func sameURL(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		normalizedHost(a) == normalizedHost(b) &&
		normalizedPath(a) == normalizedPath(b) &&
		a.RawQuery == b.RawQuery
}

func normalizedHost(u *url.URL) string {
	host := strings.ToLower(u.Host)
	switch {
	case strings.EqualFold(u.Scheme, "https"):
		return strings.TrimSuffix(host, ":443")
	case strings.EqualFold(u.Scheme, "http"):
		return strings.TrimSuffix(host, ":80")
	}
	return host
}

func normalizedPath(u *url.URL) string {
	path := u.EscapedPath()
	if path == "" {
		return "/"
	}
	var b strings.Builder
	for i := 0; i < len(path); i++ {
		if path[i] == '%' && i+2 < len(path) && isHex(path[i+1]) && isHex(path[i+2]) {
			c := unhex(path[i+1])<<4 | unhex(path[i+2])
			if isUnreserved(c) {
				b.WriteByte(c)
			} else {
				b.WriteString(strings.ToUpper(path[i : i+3]))
			}
			i += 2
			continue
		}
		b.WriteByte(path[i])
	}
	return b.String()
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= 'a':
		return c - 'a' + 10
	case c >= 'A':
		return c - 'A' + 10
	}
	return c - '0'
}

func isUnreserved(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~'
}

func urlKeyOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return urlKey(u)
}

// urlKey is equal for urls that sameURL calls the same
func urlKey(u *url.URL) string {
	return strings.ToLower(u.Scheme) + "://" + normalizedHost(u) + normalizedPath(u) + "?" + u.RawQuery
}

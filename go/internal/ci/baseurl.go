package ci

import (
	"fmt"
	"net/url"
	"strings"
)

// CheckBaseURL accepts scheme://host, with an optional port and a trailing
// slash: the crawler builds its urls from scheme and host plus a path.
func CheckBaseURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("base url %q must be scheme://host", s)
	}
	return nil
}

// ResolvePaths joins base and every target, which must be a path starting with
// "/" (the query is part of it). Urls and files are errors, so a run with a
// base url cannot reach another host by accident.
func ResolvePaths(base string, targets []string) ([]string, error) {
	if err := CheckBaseURL(base); err != nil {
		return nil, err
	}
	resolved := make([]string, len(targets))
	for i, target := range targets {
		if !isPath(target) {
			return nil, fmt.Errorf("%q is not a path: with a base url every target is a path starting with /", target)
		}
		resolved[i] = strings.TrimRight(base, "/") + target
	}
	return resolved, nil
}

// ResolveProbe joins base and a probe that is a path, any other probe stays as
// the rule file wrote it.
func ResolveProbe(base, probe string) string {
	if base == "" || !isPath(probe) {
		return probe
	}
	return strings.TrimRight(base, "/") + probe
}

func isPath(s string) bool {
	return strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//")
}

package sitecheck

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// urlList is a file of urls and paths, the source of truth that a rule compares
// links against.
type urlList struct {
	entries []string
	abs     map[string]bool
	paths   map[string]bool
}

func readURLList(file string) (*urlList, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	l := &urlList{abs: map[string]bool{}, paths: map[string]bool{}}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		u, err := url.Parse(line)
		isPath := strings.HasPrefix(line, "/") && !strings.HasPrefix(line, "//")
		isAbs := (u != nil && (u.Scheme == "http" || u.Scheme == "https")) && u.Host != ""
		if err != nil || (!isPath && !isAbs) {
			return nil, fmt.Errorf("%q: want a /path or an absolute http(s) url", line)
		}
		l.entries = append(l.entries, line)
		if isPath {
			l.paths[pathKey(u)] = true
		} else {
			l.abs[urlKey(u)] = true
		}
	}
	if len(l.entries) == 0 {
		return nil, errors.New("the list is empty")
	}
	return l, nil
}

func pathKey(u *url.URL) string { return normalizedPath(u) + "?" + u.RawQuery }

// contains says whether u is listed; a path entry stands for that path on the
// host of page
func (l *urlList) contains(u, page *url.URL) bool {
	return l.abs[urlKey(u)] || (normalizedHost(u) == normalizedHost(page) && l.paths[pathKey(u)])
}

// urls are the entries as urls, paths joined to base
func (l *urlList) urls(base *url.URL) []*url.URL {
	var out []*url.URL
	for _, e := range l.entries {
		if u, err := base.Parse(e); err == nil {
			out = append(out, u)
		}
	}
	return out
}

func (r *Rules) loadListFiles(dir string) error {
	for i := range r.List {
		rule := &r.List[i]
		for _, f := range []struct {
			key, name string
			target    **urlList
		}{
			{"allow-file", rule.AllowFile, &rule.list},
			{"urls-file", rule.URLsFile, &rule.list},
			{"require-file", rule.RequireFile, &rule.requireList},
		} {
			if f.name == "" {
				continue
			}
			file := f.name
			if !filepath.IsAbs(file) {
				file = filepath.Join(dir, file)
			}
			l, err := readURLList(file)
			if err != nil {
				return fmt.Errorf("%s %s: %w", f.key, f.name, err)
			}
			*f.target = l
		}
	}
	return nil
}

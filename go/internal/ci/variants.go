package ci

import (
	"fmt"
	"net/url"
	"strings"
)

// Variants says which ways a canonical url is spelled wrong. ExpandVariants
// lists every combination, so a run covers each way and their mixtures.
type Variants struct {
	// Scheme adds the other of http and https.
	Scheme bool
	// Hosts are the other hosts that serve the site, e.g. the apex.
	Hosts []string
	// Case adds the path in upper case and with each segment capitalized.
	Case bool
	// TrailingSlash adds the path with a trailing slash.
	TrailingSlash bool
}

// ParseVariants reads the --variants value: scheme, case, slash and host=name,
// separated by commas.
func ParseVariants(s string) (Variants, error) {
	var v Variants
	for _, item := range strings.Split(s, ",") {
		item = strings.TrimSpace(item)
		name, value, hasValue := strings.Cut(item, "=")
		switch {
		case item == "":
		case item == "scheme":
			v.Scheme = true
		case item == "case":
			v.Case = true
		case item == "slash":
			v.TrailingSlash = true
		case name == "host" && hasValue && value != "":
			v.Hosts = append(v.Hosts, value)
		default:
			return Variants{}, fmt.Errorf("unknown variant %q, want scheme, case, slash or host=<name>", item)
		}
	}
	return v, nil
}

// ExpandVariants returns each target followed by its variants, every
// combination of the spellings in v, without duplicates. The query is never
// touched and the targets have to be urls.
func ExpandVariants(targets []string, v Variants) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, target := range targets {
		u, err := url.Parse(target)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return nil, fmt.Errorf("%q is not a url: variants take a url, with --base-url a path is joined to it first", target)
		}
		path := u.EscapedPath()
		query := ""
		if u.RawQuery != "" {
			query = "?" + u.RawQuery
		}
		for _, scheme := range v.schemes(u.Scheme) {
			for _, host := range v.hosts(u.Host) {
				for _, p := range v.paths(path) {
					s := scheme + "://" + host + p + query
					if !seen[s] {
						seen[s] = true
						out = append(out, s)
					}
				}
			}
		}
	}
	return out, nil
}

func (v Variants) schemes(own string) []string {
	if !v.Scheme {
		return []string{own}
	}
	other := "http"
	if own == "http" {
		other = "https"
	}
	return []string{own, other}
}

func (v Variants) hosts(own string) []string {
	return append([]string{own}, v.Hosts...)
}

func (v Variants) paths(path string) []string {
	spellings := []string{path}
	if v.Case {
		spellings = append(spellings, mapOutsideEscapes(path, strings.ToUpper), capitalized(path))
	}
	if !v.TrailingSlash || path == "/" {
		return spellings
	}
	var out []string
	for _, p := range spellings {
		out = append(out, p)
		if !strings.HasSuffix(p, "/") {
			out = append(out, p+"/")
		}
	}
	return out
}

func capitalized(path string) string {
	b := []byte(path)
	for i := 0; i < len(b); i++ {
		switch {
		case b[i] == '%':
			i += 2
		case i > 0 && b[i] >= 'a' && b[i] <= 'z' && b[i-1] == '/':
			b[i] -= 'a' - 'A'
		}
	}
	return string(b)
}

// mapOutsideEscapes applies f to the parts of a path between %XX escapes, so the
// bytes of an encoded character stay what the request had.
func mapOutsideEscapes(path string, f func(string) string) string {
	var sb strings.Builder
	start := 0
	for i := 0; i < len(path); i++ {
		if path[i] == '%' && i+2 < len(path) {
			sb.WriteString(f(path[start:i]))
			sb.WriteString(path[i : i+3])
			i += 2
			start = i + 1
		}
	}
	sb.WriteString(f(path[start:]))
	return sb.String()
}

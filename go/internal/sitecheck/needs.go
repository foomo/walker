package sitecheck

import (
	"maps"
	"net/http"
	"slices"
)

// HeaderNames lists the response headers the active response rules read, sorted
// and canonical. Only these need to be kept as evidence.
func (r *Rules) HeaderNames() []string {
	names := map[string]bool{}
	for i := range r.List {
		rule := &r.List[i]
		if !r.active(rule) || rule.hostScoped() {
			continue
		}
		if rule.Type == "header" {
			names[http.CanonicalHeaderKey(rule.Name)] = true
		}
		if rule.When.ContentType != "" {
			names["Content-Type"] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

// NeedsHTTP2 reports whether a response rule reads the negotiated protocol, so
// the client has to offer h2 for the evidence to mean anything.
func (r *Rules) NeedsHTTP2() bool {
	for i := range r.List {
		rule := &r.List[i]
		if rule.Type == "proto" && r.active(rule) && !rule.hostScoped() {
			return true
		}
	}
	return false
}

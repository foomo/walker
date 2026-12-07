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
		if rule.Type == "header" || (rule.Type == "subresource" && rule.Check == "header") {
			names[http.CanonicalHeaderKey(rule.Name)] = true
		}
		if rule.Type == "subresource" && (rule.Check == "canonical" || rule.Check == "image" || rule.Check == "font-display" || rule.Check == "indexable") {
			names["Content-Type"] = true
		}
		if rule.Type == "subresource" && rule.Check == "indexable" {
			names["X-Robots-Tag"] = true
		}
		for _, source := range rule.Sources {
			if source.Header != "" {
				names[http.CanonicalHeaderKey(source.Header)] = true
			}
		}
		if rule.When.Indexable != nil {
			names["X-Robots-Tag"] = true
		}
		for _, c := range rule.When.Header {
			names[http.CanonicalHeaderKey(c.Name)] = true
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

// RuleInfo names a rule for reports.
type RuleInfo struct {
	ID, Type string
	Tags     []string
}

// Active lists the rules that run: not the ones a decision switches off.
func (r *Rules) Active() []RuleInfo {
	var out []RuleInfo
	for i := range r.List {
		rule := &r.List[i]
		if r.active(rule) {
			out = append(out, RuleInfo{ID: rule.ID, Tags: slices.Clone(rule.Tags), Type: rule.Type})
		}
	}
	return out
}

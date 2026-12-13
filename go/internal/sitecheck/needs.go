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
	for rule := range r.rules() {
		if rule.hostScoped() {
			continue
		}
		if rule.Type == RuleTypeHeader || (rule.Type == RuleTypeSubresource && rule.Check == CheckTypeHeader) {
			names[http.CanonicalHeaderKey(rule.Name)] = true
		}
		if rule.Type == RuleTypeSubresource && slices.Contains(bodyCheckTypes, rule.Check) {
			names["Content-Type"] = true
		}
		if rule.Type == RuleTypeSubresource && rule.Check == CheckTypeIndexable {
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
	for rule := range r.rules(RuleTypeProto) {
		if !rule.hostScoped() {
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
	for rule := range r.rules() {
		out = append(out, RuleInfo{ID: rule.ID, Tags: slices.Clone(rule.Tags), Type: string(rule.Type)})
	}
	return out
}

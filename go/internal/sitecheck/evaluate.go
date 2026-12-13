package sitecheck

import (
	"fmt"
	"iter"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/foomo/walker/go/internal/vo"
)

// Outcome is what rules found on a subject, and which of them had something to
// check there: a rule whose `when` matched nothing, or that is for another kind
// of url, is neither passed nor failed.
type Outcome struct {
	Findings []vo.CheckFinding
	// Ran are the ids of the rules that were evaluated, in rule order
	Ran []string
}

// Passed are the rules that ran and found nothing.
func (o Outcome) Passed() []string {
	failed := map[string]bool{}
	for _, f := range o.Findings {
		failed[f.Rule] = true
	}
	var out []string
	for _, id := range o.Ran {
		if !failed[id] {
			out = append(out, id)
		}
	}
	return out
}

// EvaluateResponse runs the response rules on the hops of one request. kind is
// KindPage for a crawled or listed page and KindProbe for a probe URL.
func (r *Rules) EvaluateResponse(ev vo.ResponseEvidence, kind Kind) []vo.CheckFinding {
	return r.CheckResponse(ev, kind).Findings
}

// CheckResponse is EvaluateResponse that also says which rules ran.
func (r *Rules) CheckResponse(ev vo.ResponseEvidence, kind Kind) Outcome {
	var out Outcome
	for rule := range r.rules() {
		if rule.hostScoped() || (rule.When.Kind != "" && rule.When.Kind != kind) {
			continue
		}
		findings, ran := rule.evaluate(rule.Type, ev)
		out.Findings = append(out.Findings, findings...)
		if ran {
			out.Ran = append(out.Ran, rule.ID)
		}
	}
	return out
}

// evaluate runs the assertion of a rule type (header, proto, status or redirect)
// of the rule on the hops of one request and says whether it applied. A subresource
// rule runs its check on the response of the subresource this way.
func (rule *Rule) evaluate(as RuleType, ev vo.ResponseEvidence) (findings []vo.CheckFinding, ran bool) {
	switch as {
	case RuleTypeHeader:
		for _, h := range rule.hops(ev) {
			ran = true
			findings = append(findings, rule.checkHeader(h)...)
		}
	case RuleTypeProto:
		for _, h := range rule.hops(ev) {
			ran = true
			if !slices.Contains(rule.Expect, h.Proto) {
				findings = append(findings, rule.finding(h.URL, "protocol %s, want %s", h.Proto, strings.Join(rule.Expect, " or ")))
			}
		}
	case RuleTypeStatus:
		for _, h := range rule.hops(ev) {
			ran = true
			if !slices.ContainsFunc(rule.Expect, func(p string) bool { return statusMatches(p, h.Status) }) {
				findings = append(findings, rule.finding(h.URL, "status %d, want %s", h.Status, strings.Join(rule.Expect, " or ")))
			}
		}
	case RuleTypeRedirect:
		findings, ran = rule.checkRedirect(ev)
	}
	return findings, ran
}

// rules are the active rules of the given types in the order of the file, all
// active rules without a type
func (r *Rules) rules(types ...RuleType) iter.Seq[*Rule] {
	return func(yield func(*Rule) bool) {
		for i := range r.List {
			rule := &r.List[i]
			if (len(types) == 0 || slices.Contains(types, rule.Type)) && r.active(rule) && !yield(rule) {
				return
			}
		}
	}
}

func (r *Rules) has(types ...RuleType) bool {
	for range r.rules(types...) {
		return true
	}
	return false
}

func (r *Rules) active(rule *Rule) bool {
	if rule.EnabledIf != "" && !r.Decisions[rule.EnabledIf] {
		return false
	}
	return rule.DisabledIf == "" || !r.Decisions[rule.DisabledIf]
}

func (rule *Rule) hostScoped() bool {
	return rule.Scope == "host" || rule.Type == RuleTypeTLS || rule.Type == RuleTypeCertificate
}

func (rule *Rule) level() vo.ValidationLevel {
	switch rule.Severity {
	case "warning":
		return vo.ValidationLevelWarning
	case "info":
		return vo.ValidationLevelInfo
	}
	return vo.ValidationLevelError
}

func (rule *Rule) finding(subject, format string, args ...any) vo.CheckFinding {
	return vo.CheckFinding{
		Rule:    rule.ID,
		Tags:    slices.Clone(rule.Tags),
		Level:   rule.level(),
		URL:     subject,
		Message: fmt.Sprintf(format, args...),
	}
}

func (rule *Rule) hops(ev vo.ResponseEvidence) []vo.Hop {
	if len(ev.Hops) == 0 {
		return nil
	}
	last := len(ev.Hops) - 1
	var candidates []vo.Hop
	switch rule.When.Hop {
	case "any":
		candidates = ev.Hops
	case "redirect":
		candidates = ev.Hops[:last]
	default:
		candidates = ev.Hops[last:]
	}
	var out []vo.Hop
	for _, h := range candidates {
		if rule.When.matches(h) {
			out = append(out, h)
		}
	}
	return out
}

func (w When) matches(h vo.Hop) bool {
	u, err := url.Parse(h.URL)
	if err != nil {
		return false
	}
	if w.Scheme != "" && u.Scheme != w.Scheme {
		return false
	}
	if w.Own && !ownsHost(w.ownHosts, u.Host) {
		return false
	}
	if w.Status != "" && !statusMatches(w.Status, h.Status) {
		return false
	}
	if w.urlRe != nil && !w.urlRe.MatchString(h.URL) {
		return false
	}
	if w.notURLRe != nil && w.notURLRe.MatchString(h.URL) {
		return false
	}
	if w.Host != "" {
		if ok, err := path.Match(w.Host, u.Hostname()); err != nil || !ok {
			return false
		}
	}
	for _, c := range w.Header {
		if !c.holds(h.Headers[http.CanonicalHeaderKey(c.Name)]) {
			return false
		}
	}
	if w.ContentType != "" {
		ct := strings.ToLower(first(h.Headers[http.CanonicalHeaderKey("Content-Type")]))
		if !strings.HasPrefix(ct, strings.ToLower(w.ContentType)) {
			return false
		}
	}
	return true
}

func (c HeaderCondition) holds(lines []string) bool {
	switch {
	case c.Absent:
		return len(lines) == 0
	case c.re != nil:
		return slices.ContainsFunc(lines, c.re.MatchString)
	case c.notRe != nil:
		return !slices.ContainsFunc(lines, c.notRe.MatchString)
	}
	return false
}

func statusMatches(pattern string, code int) bool {
	if len(pattern) == 3 && strings.HasSuffix(pattern, "xx") {
		return strconv.Itoa(code/100) == pattern[:1]
	}
	return strconv.Itoa(code) == pattern
}

func first(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// checkRedirect also says whether the rule applies: only to a chain that starts
// on its from scheme
func (rule *Rule) checkRedirect(ev vo.ResponseEvidence) ([]vo.CheckFinding, bool) {
	if len(ev.Hops) == 0 {
		return nil, false
	}
	start, end := ev.Hops[0], ev.Hops[len(ev.Hops)-1]
	su, errStart := url.Parse(start.URL)
	eu, errEnd := url.Parse(end.URL)
	if errStart != nil || errEnd != nil || (rule.From != "any" && su.Scheme != rule.From) || !rule.When.matches(start) {
		return nil, false
	}
	redirects := len(ev.Hops) - 1
	var out []vo.CheckFinding
	if loop := loopedURL(ev.Hops); loop != "" {
		out = append(out, rule.finding(start.URL, "redirect loop: %s is requested twice", loop))
	}
	if rule.Target != nil && !rule.Target.PathMapping && rule.Target.isCanonical(start.URL) {
		if redirects > 0 {
			out = append(out, rule.finding(start.URL, "already canonical, redirects %d times to %s", redirects, end.URL))
		}
		return out, true
	}
	if rule.Hops != nil && redirects != *rule.Hops {
		out = append(out, rule.finding(start.URL, "%d redirects, want %d", redirects, *rule.Hops))
	}
	if rule.MaxHops != nil && redirects > *rule.MaxHops {
		out = append(out, rule.finding(start.URL, "%d redirects, max %d", redirects, *rule.MaxHops))
	}
	if rule.Code != 0 && redirects > 0 && start.Status != rule.Code {
		out = append(out, rule.finding(start.URL, "first redirect is %d, want %d", start.Status, rule.Code))
	}
	if rule.To != "" && eu.Scheme != rule.To {
		out = append(out, rule.finding(start.URL, "ends on %s, want %s", eu.Scheme, rule.To))
	}
	if rule.Target != nil {
		out = append(out, rule.checkTarget(ev)...)
	}
	return out, true
}

func (rule *Rule) checkHeader(h vo.Hop) []vo.CheckFinding {
	lines := h.Headers[http.CanonicalHeaderKey(rule.Name)]
	var out []vo.CheckFinding
	if rule.Count != nil && len(lines) != *rule.Count {
		out = append(out, rule.finding(h.URL, "%s: %d header lines, want %d", rule.Name, len(lines), *rule.Count))
	}
	if rule.Value != nil {
		out = append(out, rule.checkValue(h.URL, lines)...)
	}
	if rule.Contains != "" {
		switch {
		case len(lines) == 0:
			out = append(out, rule.finding(h.URL, "%s: header missing", rule.Name))
		case !strings.Contains(strings.Join(lines, "; "), rule.Contains):
			out = append(out, rule.finding(h.URL, "%s: %q does not contain %q", rule.Name, strings.Join(lines, "; "), rule.Contains))
		}
	}
	if rule.AbsentText != "" && strings.Contains(strings.Join(lines, "; "), rule.AbsentText) {
		out = append(out, rule.finding(h.URL, "%s: %q contains %q, want it absent", rule.Name, strings.Join(lines, "; "), rule.AbsentText))
	}
	return out
}

func (rule *Rule) checkValue(subject string, lines []string) []vo.CheckFinding {
	if len(lines) == 0 {
		if rule.Value.Optional {
			return nil
		}
		return []vo.CheckFinding{rule.finding(subject, "%s: header missing", rule.Name)}
	}
	if rule.Value.Join {
		lines = []string{strings.Join(lines, ", ")}
	}
	var out []vo.CheckFinding
	for _, line := range lines {
		m := rule.Value.re.FindStringSubmatch(line)
		if m == nil {
			if !rule.Value.Optional {
				out = append(out, rule.finding(subject, "%s: %q does not match %s", rule.Name, line, rule.Value.Regex))
			}
			continue
		}
		if len(m) < 2 {
			continue
		}
		n, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		if rule.Value.Min != nil && n < *rule.Value.Min {
			out = append(out, rule.finding(subject, "%s: %d is below %d", rule.Name, n, *rule.Value.Min))
		}
		if rule.Value.Max != nil && n > *rule.Value.Max {
			out = append(out, rule.finding(subject, "%s: %d is above %d", rule.Name, n, *rule.Value.Max))
		}
	}
	return out
}

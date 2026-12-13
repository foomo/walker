package sitecheck

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
)

var pageRuleTypes = []RuleType{
	RuleTypeReference, RuleTypeEqual, RuleTypeOracle, RuleTypeCount, RuleTypeNoscript, RuleTypeJSONLD, RuleTypeSize, RuleTypeNesting,
	RuleTypeText, RuleTypeTemplate, RuleTypeUnique, RuleTypeCrossPage, RuleTypeSubresource, RuleTypeRobots,
	RuleTypeSubresourceScheme, RuleTypeLinkScheme, RuleTypeCanonicalOf, RuleTypeReciprocal, RuleTypeSitemapCoverage, RuleTypeSitemapAgree,
}

// collectorRuleTypes only collect from a page, a later step judges them, so
// what the page's response was does not reach them
var collectorRuleTypes = []RuleType{RuleTypeUnique, RuleTypeCrossPage, RuleTypeSubresource, RuleTypeRobots, RuleTypeReciprocal, RuleTypeSitemapCoverage, RuleTypeSitemapAgree}

// fetchedURLRuleTypes read when.url of the url they fetch, not of the page
var fetchedURLRuleTypes = []RuleType{RuleTypeSubresource, RuleTypeRobots}

func (rule *Rule) readsPage() bool { return slices.Contains(pageRuleTypes, rule.Type) }

// judgesPage is true for the rules that CheckPage runs on a page and its response
func (rule *Rule) judgesPage() bool {
	return rule.readsPage() && !slices.Contains(collectorRuleTypes, rule.Type)
}

// PageContext is what a page rule may need to know besides the page: how it
// was answered and how to read the robots.txt of its host.
type PageContext struct {
	// Status of the response, 0 if unknown, which counts as 200
	Status int
	// Evidence of the request; the header X-Robots-Tag of its last hop is read
	Evidence *vo.ResponseEvidence
	// Robots reads the robots.txt that governs a page url, nil if there is no way to
	Robots func(context.Context, *url.URL) (*Robots, error)
}

type robotsReader func(*url.URL) (*Robots, error)

func (pc PageContext) robotsReader(ctx context.Context) robotsReader {
	if pc.Robots == nil {
		return nil
	}
	return func(pageURL *url.URL) (*Robots, error) { return pc.Robots(ctx, pageURL) }
}

func (pc PageContext) status() int {
	if pc.Status == 0 {
		return http.StatusOK
	}
	return pc.Status
}

// headers are the response headers kept of the last hop
func (pc PageContext) headers() http.Header {
	if pc.Evidence == nil || len(pc.Evidence.Hops) == 0 {
		return nil
	}
	return pc.Evidence.Hops[len(pc.Evidence.Hops)-1].Headers
}

func (pc PageContext) xRobotsTag() []string {
	return pc.headers()[http.CanonicalHeaderKey("X-Robots-Tag")]
}

// appliesTo says whether a rule that reads a page is for this page: its url
// conditions and the selectors it has or must not have.
func (rule *Rule) appliesTo(doc *goquery.Document, pageURL *url.URL) bool {
	ok, _ := rule.appliesToPage(doc, pageURL, PageContext{}, nil)
	return ok
}

// appliesToPage is appliesTo for a page with its response. A page that
// when.robots cannot be judged for applies, with the reason as error: the
// rule has to fail then, it must not pass unchecked.
func (rule *Rule) appliesToPage(doc *goquery.Document, pageURL *url.URL, pc PageContext, robots robotsReader) (bool, error) {
	if !rule.readsPage() {
		return true, nil
	}
	w := &rule.When
	if rule.judgesPage() && !rule.matchesStatus(pc.status()) {
		return false, nil
	}
	if !slices.Contains(fetchedURLRuleTypes, rule.Type) {
		page := pageURL.String()
		if w.urlRe != nil && !w.urlRe.MatchString(page) || w.notURLRe != nil && w.notURLRe.MatchString(page) {
			return false, nil
		}
	}
	for _, sel := range w.hasSel {
		if doc.FindMatcher(sel).Length() == 0 {
			return false, nil
		}
	}
	for _, sel := range w.notHasSel {
		if doc.FindMatcher(sel).Length() > 0 {
			return false, nil
		}
	}
	if w.Indexable != nil && (noindexReason(pc.xRobotsTag(), doc, w.Agent) == "") != *w.Indexable {
		return false, nil
	}
	if w.Robots != "" {
		allowed, err := rule.robotsAllows(pageURL, robots)
		if err != nil {
			return true, err
		}
		if allowed != (w.Robots == "allowed") {
			return false, nil
		}
	}
	return true, nil
}

func (rule *Rule) robotsAllows(pageURL *url.URL, read robotsReader) (bool, error) {
	if read == nil {
		return false, errors.New("when robots: there is no way to read robots.txt here")
	}
	robots, err := read(pageURL)
	if err != nil {
		return false, fmt.Errorf("when robots: robots.txt could not be read: %w", err)
	}
	agent := rule.When.Agent
	if agent == "" {
		agent = "*"
	}
	return robots.Allows(agent, pageURL), nil
}

var statusPattern = regexp.MustCompile(`^[1-5](\d\d|xx)$`)

// matchesStatus applies on-status, which is 2xx by default
func (rule *Rule) matchesStatus(status int) bool {
	if len(rule.OnStatus) == 0 {
		return is2xx(status)
	}
	return slices.ContainsFunc(rule.OnStatus, func(p string) bool { return statusMatches(p, status) })
}

// WantsStatus says whether a page rule is for pages answered with this status,
// so the body of such a response is worth reading. Successful ones always are.
func (r *Rules) WantsStatus(status int) bool {
	if is2xx(status) {
		return true
	}
	for rule := range r.rules() {
		if rule.judgesPage() && len(rule.OnStatus) > 0 && rule.matchesStatus(status) {
			return true
		}
	}
	return false
}

// WantsRedirectBodies says whether a page rule is for the answer of a redirect
// itself, not for the page it leads to.
func (r *Rules) WantsRedirectBodies() bool {
	for rule := range r.rules() {
		if rule.judgesPage() && slices.ContainsFunc(rule.OnStatus, func(p string) bool { return p[0] == '3' }) {
			return true
		}
	}
	return false
}

func lintOnStatus(rule *Rule, l *linter) {
	if len(rule.OnStatus) == 0 {
		return
	}
	if !rule.judgesPage() {
		l.addf("on-status", "on-status is for rules that judge a page: not %s", rule.Type)
	}
	for _, p := range rule.OnStatus {
		if !statusPattern.MatchString(p) {
			l.addf("on-status", "on-status: invalid status %q, want a code such as 404 or a class such as 4xx", p)
		}
	}
}

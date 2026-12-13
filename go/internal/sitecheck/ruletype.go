package sitecheck

import "strings"

// RuleType is the `type` of a rule.
type RuleType string

const (
	RuleTypeHeader            RuleType = "header"
	RuleTypeProto             RuleType = "proto"
	RuleTypeStatus            RuleType = "status"
	RuleTypeRedirect          RuleType = "redirect"
	RuleTypeSubresourceScheme RuleType = "subresource-scheme"
	RuleTypeLinkScheme        RuleType = "link-scheme"
	RuleTypeTLS               RuleType = "tls"
	RuleTypeCertificate       RuleType = "certificate"
	RuleTypeSubresource       RuleType = "subresource"
	RuleTypeCrossPage         RuleType = "cross-page"
	RuleTypeReference         RuleType = "reference"
	RuleTypeSitemap           RuleType = "sitemap"
	RuleTypeRobots            RuleType = "robots"
	RuleTypeRobotsFile        RuleType = "robots-file"
	RuleTypeEqual             RuleType = "equal"
	RuleTypeOracle            RuleType = "oracle"
	RuleTypeCount             RuleType = "count"
	RuleTypeNoscript          RuleType = "noscript"
	RuleTypeJSONLD            RuleType = "jsonld"
	RuleTypeLinkedFrom        RuleType = "linked-from"
	RuleTypeParity            RuleType = "parity"
	RuleTypeRendered          RuleType = "rendered"
	RuleTypeSize              RuleType = "size"
	RuleTypeNesting           RuleType = "nesting"
	RuleTypeClickDepth        RuleType = "click-depth"
	RuleTypeText              RuleType = "text"
	RuleTypeTemplate          RuleType = "template"
	RuleTypeUnique            RuleType = "unique"
	RuleTypeReciprocal        RuleType = "reciprocal"
	RuleTypeSitemapCoverage   RuleType = "sitemap-coverage"
	RuleTypeSitemapAgree      RuleType = "sitemap-agree"
	RuleTypeCanonicalOf       RuleType = "canonical-of"
	RuleTypeWebVitals         RuleType = "web-vitals"
	RuleTypeTTFB              RuleType = "ttfb"
	RuleTypeConsole           RuleType = "console"
)

var ruleTypes = []RuleType{
	RuleTypeHeader, RuleTypeProto, RuleTypeStatus, RuleTypeRedirect,
	RuleTypeSubresourceScheme, RuleTypeLinkScheme, RuleTypeTLS, RuleTypeCertificate,
	RuleTypeSubresource, RuleTypeCrossPage, RuleTypeReference, RuleTypeSitemap, RuleTypeRobots, RuleTypeRobotsFile,
	RuleTypeEqual, RuleTypeOracle, RuleTypeCount, RuleTypeNoscript, RuleTypeJSONLD,
	RuleTypeLinkedFrom, RuleTypeParity, RuleTypeRendered, RuleTypeSize, RuleTypeNesting, RuleTypeClickDepth,
	RuleTypeText, RuleTypeTemplate, RuleTypeUnique, RuleTypeReciprocal, RuleTypeSitemapCoverage, RuleTypeSitemapAgree,
	RuleTypeCanonicalOf, RuleTypeWebVitals, RuleTypeTTFB, RuleTypeConsole,
}

// CheckType is the `check` of a subresource rule: what it asserts about the
// response of each url.
type CheckType string

const (
	CheckTypeHeader      CheckType = "header"
	CheckTypeStatus      CheckType = "status"
	CheckTypeRedirect    CheckType = "redirect"
	CheckTypeCanonical   CheckType = "canonical"
	CheckTypeImage       CheckType = "image"
	CheckTypeFontDisplay CheckType = "font-display"
	CheckTypeIndexable   CheckType = "indexable"
)

var checkTypes = []CheckType{
	CheckTypeHeader, CheckTypeStatus, CheckTypeRedirect, CheckTypeCanonical,
	CheckTypeImage, CheckTypeFontDisplay, CheckTypeIndexable,
}

var bodyCheckTypes = []CheckType{CheckTypeCanonical, CheckTypeImage, CheckTypeFontDisplay, CheckTypeIndexable}

// Kind says what a response rule looks at: a page of the run or a probe url.
type Kind string

const (
	KindPage  Kind = "page"
	KindProbe Kind = "probe"
)

func joined[S ~string](values []S, sep string) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = string(v)
	}
	return strings.Join(parts, sep)
}

package vo

import (
	"time"

	"github.com/foomo/walker/go/internal/semanticshape"
)

type LinkList map[string]int

type Redirect struct {
	Code int
	URL  string
}

type ScrapeResult struct {
	// index || noindex
	// <link rel="next" href="/damen/damentaschen/alle-taschen?page=2">
	// <meta name="robots" content="index,follow,noodp">
	TargetURL        string
	Redirects        []Redirect
	Error            string
	Code             int
	ValidationReport *semanticshape.Report
	ValidationError  string
	Status           string
	ContentType      string
	Length           int
	Links            LinkList
	NormalizedLinks  LinkList
	// Duration is the time until the response headers arrived, redirects included.
	Duration time.Duration
	// TTFB (time to first byte) of the final response: from the start of its
	// request, connection setup included, to the first byte of the response.
	TTFB        time.Duration
	Time        time.Time
	Structure   Structure
	Validations []ResultValidation
	Data        interface{}
	Group       string
	// Evidence and Checks are only set when the walk has a checks file, see
	// package sitecheck
	Evidence *ResponseEvidence
	Checks   []CheckFinding
	// RulesRun are the ids of the checks that had something to check on this
	// response, so a rule that found nothing can be told from one that did not apply
	RulesRun []string
	// Hosts are the https hosts the response and its subresources touch, set
	// when the checks have host rules
	Hosts []string
	// Subresources are the urls the page references for the subresource rules
	// of the checks, they are fetched once after the walk
	Subresources []SubresourceRef
	// CrossPage are the values the page contributes to the cross-page rules
	CrossPage []CrossPageValue
	// LinkSets are the urls the page links to for the linked-from rules of the
	// checks
	LinkSets []LinkSet
	// RefSets are the urls the page names for the reciprocal and sitemap rules
	// of the checks
	RefSets []RefSet
}

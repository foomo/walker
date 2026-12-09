package vo

// Hop is one response of a request chain. Header keys are canonical
// (http.CanonicalHeaderKey) and only the headers a rule names are kept.
type Hop struct {
	// URL is the URL that was requested
	URL    string
	Status int
	// Proto is the negotiated protocol, eg HTTP/1.1 or HTTP/2.0
	Proto string
	// TLSVersion is "1.3" and so on, empty for plain http
	TLSVersion string
	ALPN       string
	Headers    map[string][]string
}

// ResponseEvidence holds the hops of one request in order, the last one is the
// final response.
type ResponseEvidence struct {
	Hops []Hop
}

// CheckFinding is a rule that a page, a hop or a host broke.
type CheckFinding struct {
	Rule string
	// Tags are the free-form tags of the rule
	Tags    []string
	Level   ValidationLevel
	URL     string
	Message string
	// Source is the page that referenced the url, for the rules that fetch what
	// a page references; empty for the rest
	Source string
}

// SubresourceRef is a url a page references that a subresource rule selected.
type SubresourceRef struct {
	Rule string
	URL  string
	// Declared are the values the page states about the url, for the image
	// check: width and height
	Declared map[string]string
}

// CrossPageValue is what a page contributes to a cross-page rule: the entity
// it belongs to and the values read from it, sorted and distinct.
type CrossPageValue struct {
	Rule   string
	Entity string
	Values []string
}

// LinkSet is the urls a page links to, for a linked-from rule.
type LinkSet struct {
	Rule string
	URLs []string
}

// Ref is a url that a page or a sitemap entry names, with the key it names it
// under (the value of an attribute such as hreflang), empty without one.
type Ref struct {
	Key string
	URL string
}

// RefSet is what a page names for a reciprocal, sitemap-coverage or
// sitemap-agree rule: its distinct references, sorted by url and key.
type RefSet struct {
	Rule string
	Refs []Ref
}

// SitemapLink is a link element inside a sitemap url entry (xhtml:link) with
// all its attributes.
type SitemapLink struct {
	Href  string
	Attrs map[string]string
}

// SitemapEntry is a url entry of a sitemap: its loc and its link elements.
type SitemapEntry struct {
	Loc   string
	Links []SitemapLink
}

// SitemapSet is the entries of one sitemap that lists urls. Probe is the url
// that led to it: the sitemap itself, or the index it was found in.
type SitemapSet struct {
	URL     string
	Probe   string
	Entries []SitemapEntry
	// Error is set when the sitemap could not be loaded or is none
	Error string
}

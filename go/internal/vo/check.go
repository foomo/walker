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
}

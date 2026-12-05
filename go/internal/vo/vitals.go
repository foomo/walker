package vo

import "time"

// VitalsElement is an element Lighthouse names in a report: the largest
// contentful paint or a layout shift.
type VitalsElement struct {
	Tag      string
	Selector string
	Snippet  string
	// Score is the layout shift value of the element, 0 for the LCP element
	Score float64
}

// WebVitals is what the web-vitals and ttfb rules measured on a page.
type WebVitals struct {
	FormFactor        string
	Runs              int
	LighthouseVersion string
	LCP               time.Duration
	FCP               time.Duration
	TBT               time.Duration
	LongestTask       time.Duration
	TTFB              time.Duration
	CLS               float64
	// Score is the Lighthouse performance score, 0 to 100
	Score          float64
	LCPElement     VitalsElement
	TTFBPercentile int
	TTFBRequests   int
}

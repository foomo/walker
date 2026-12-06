package sitecheck

import (
	"regexp"
	"strings"
	"time"
)

// Lighthouse lists main-thread tasks from this length, a smaller budget could
// never be judged.
const lighthouseTaskFloor = 50 * time.Millisecond

func lintVitalsKeys(rule *Rule, add func(string, string, ...any)) {
	if rule.Type != "web-vitals" {
		for key, set := range map[string]bool{
			"form-factor": rule.FormFactor != "", "runs": rule.Runs != 0, "lighthouse-major": rule.LighthouseMajor != nil,
			"send-headers": rule.SendHeaders, "max-lcp": rule.MaxLCP != nil, "max-fcp": rule.MaxFCP != nil,
			"max-tbt": rule.MaxTBT != nil, "max-lcp-worst": rule.MaxLCPWorst != nil, "max-task": rule.MaxTask != nil,
			"max-cls": rule.MaxCLS != nil, "min-score": rule.MinScore != nil, "lcp-element": rule.LCPElement != nil,
			"forbid-shift": len(rule.ForbidShift) > 0, "allow-origins": len(rule.AllowOrigins) > 0,
			"max-duplicate-downloads": rule.MaxDuplicateDownloads != nil,
		} {
			if set {
				add(key, "%s is only for web-vitals rules", key)
			}
		}
	}
	if rule.Type != "ttfb" {
		for key, set := range map[string]bool{
			"max-ttfb": rule.MaxTTFB != nil, "percentile": rule.Percentile != nil,
			"requests": rule.Requests != nil, "warmup": rule.Warmup != nil,
		} {
			if set {
				add(key, "%s is only for ttfb rules", key)
			}
		}
	}
}

func lintSelection(rule *Rule, add func(string, string, ...any)) {
	lintPageSample(rule, add)
	if rule.Sample <= 0 && rule.When.URL == "" {
		add("", "%s needs sample or when.url, an unbounded run would audit every page", rule.Type)
	}
}

func lintWebVitals(rule *Rule, add func(string, string, ...any)) {
	lintSelection(rule, add)
	switch rule.FormFactor {
	case "", "mobile", "desktop":
	default:
		add("form-factor", "unknown form-factor %q, want mobile or desktop", rule.FormFactor)
	}
	if rule.Runs < 0 || rule.Runs == 0 && rule.keyLines["runs"] != 0 {
		add("runs", "runs must be 1 or more")
	}
	if rule.MinScore != nil && (*rule.MinScore < 0 || *rule.MinScore > 100) {
		add("min-score", "min-score is a percentage, 0 to 100")
	}
	if rule.MaxLCP != nil && rule.MaxLCPWorst != nil && *rule.MaxLCPWorst < *rule.MaxLCP {
		add("max-lcp-worst", "max-lcp-worst is below max-lcp, the slowest run is never faster than the median")
	}
	if rule.MaxTask != nil && *rule.MaxTask < lighthouseTaskFloor {
		add("max-task", "max-task is below %s, Lighthouse does not list shorter tasks", lighthouseTaskFloor)
	}
	rule.lcpForbidRe = nil
	if rule.LCPElement != nil {
		for _, pattern := range rule.LCPElement.Forbid {
			re, err := regexp.Compile(pattern)
			if err != nil {
				add("lcp-element", "forbid regex: %v", err)
				continue
			}
			rule.lcpForbidRe = append(rule.lcpForbidRe, re)
		}
		for _, tag := range rule.LCPElement.AllowTags {
			if strings.TrimSpace(tag) == "" {
				add("lcp-element", "allow-tags must not be empty")
			}
		}
	}
	rule.shiftForbidRe = nil
	for _, pattern := range rule.ForbidShift {
		re, err := regexp.Compile(pattern)
		if err != nil {
			add("forbid-shift", "regex: %v", err)
			continue
		}
		rule.shiftForbidRe = append(rule.shiftForbidRe, re)
	}
	for _, entry := range rule.AllowOrigins {
		if strings.TrimSpace(entry) == "" {
			add("allow-origins", "allow-origins must not have an empty entry")
		}
	}
	if rule.MaxDuplicateDownloads != nil && *rule.MaxDuplicateDownloads < 0 {
		add("max-duplicate-downloads", "max-duplicate-downloads must not be negative")
	}
	hasBudget := len(rule.AllowOrigins) > 0 || rule.MaxDuplicateDownloads != nil || rule.MaxLCP != nil || rule.MaxFCP != nil || rule.MaxTBT != nil || rule.MaxLCPWorst != nil ||
		rule.MaxTask != nil || rule.MaxCLS != nil || rule.MinScore != nil || rule.LCPElement != nil || len(rule.ForbidShift) > 0
	if !hasBudget {
		add("", "web-vitals rule needs a budget: one of max-lcp, max-fcp, max-tbt, max-cls, min-score, max-lcp-worst, max-task, lcp-element, forbid-shift, allow-origins, max-duplicate-downloads")
	}
}

func lintTTFB(rule *Rule, add func(string, string, ...any)) {
	lintSelection(rule, add)
	if rule.MaxTTFB == nil {
		add("", "ttfb rule needs max-ttfb")
	}
	if rule.Percentile != nil && (*rule.Percentile < 1 || *rule.Percentile > 100) {
		add("percentile", "percentile is 1 to 100")
	}
	if rule.Requests != nil && *rule.Requests < 5 {
		add("requests", "requests must be at least 5")
	}
	if rule.Warmup != nil && *rule.Warmup < 0 {
		add("warmup", "warmup must not be negative")
	}
}

// ElementRule is what a web-vitals rule demands of the element Lighthouse
// names as the largest contentful paint.
type ElementRule struct {
	AllowTags StringList `yaml:"allow-tags"`
	Forbid    StringList `yaml:"forbid"`
	// Preloaded asks that the element is an image fetched by a link preload
	Preloaded bool `yaml:"preloaded"`
}

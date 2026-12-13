package sitecheck

import (
	"regexp"
	"strings"
	"time"
)

// Lighthouse lists main-thread tasks from this length, a smaller budget could
// never be judged.
const lighthouseTaskFloor = 50 * time.Millisecond

func lintVitalsKeys(rule *Rule, l *linter) {
	if rule.Type != RuleTypeWebVitals {
		l.onlyFor("web-vitals rules",
			keySet{"form-factor", rule.FormFactor != ""}, keySet{"runs", rule.Runs != 0}, keySet{"lighthouse-major", rule.LighthouseMajor != nil},
			keySet{"send-headers", rule.SendHeaders}, keySet{"max-lcp", rule.MaxLCP != nil}, keySet{"max-fcp", rule.MaxFCP != nil},
			keySet{"max-tbt", rule.MaxTBT != nil}, keySet{"max-lcp-worst", rule.MaxLCPWorst != nil}, keySet{"max-task", rule.MaxTask != nil},
			keySet{"max-cls", rule.MaxCLS != nil}, keySet{"min-score", rule.MinScore != nil}, keySet{"lcp-element", rule.LCPElement != nil},
			keySet{"forbid-shift", len(rule.ForbidShift) > 0}, keySet{"allow-origins", len(rule.AllowOrigins) > 0},
			keySet{"max-duplicate-downloads", rule.MaxDuplicateDownloads != nil})
	}
	if rule.Type != RuleTypeTTFB {
		l.onlyFor("ttfb rules",
			keySet{"max-ttfb", rule.MaxTTFB != nil}, keySet{"percentile", rule.Percentile != nil},
			keySet{"requests", rule.Requests != nil}, keySet{"warmup", rule.Warmup != nil})
	}
}

func lintSelection(rule *Rule, l *linter) {
	lintPageSample(rule, l)
	if rule.Sample <= 0 && rule.When.URL == "" {
		l.addf("", "%s needs sample or when.url, an unbounded run would audit every page", rule.Type)
	}
}

func lintWebVitals(rule *Rule, l *linter) {
	lintSelection(rule, l)
	switch rule.FormFactor {
	case "", "mobile", "desktop":
	default:
		l.addf("form-factor", "unknown form-factor %q, want mobile or desktop", rule.FormFactor)
	}
	if rule.Runs < 0 || rule.Runs == 0 && rule.keyLines["runs"] != 0 {
		l.addf("runs", "runs must be 1 or more")
	}
	if rule.MinScore != nil && (*rule.MinScore < 0 || *rule.MinScore > 100) {
		l.addf("min-score", "min-score is a percentage, 0 to 100")
	}
	if rule.MaxLCP != nil && rule.MaxLCPWorst != nil && *rule.MaxLCPWorst < *rule.MaxLCP {
		l.addf("max-lcp-worst", "max-lcp-worst is below max-lcp, the slowest run is never faster than the median")
	}
	if rule.MaxTask != nil && *rule.MaxTask < lighthouseTaskFloor {
		l.addf("max-task", "max-task is below %s, Lighthouse does not list shorter tasks", lighthouseTaskFloor)
	}
	rule.lcpForbidRe = nil
	if rule.LCPElement != nil {
		for _, pattern := range rule.LCPElement.Forbid {
			re, err := regexp.Compile(pattern)
			if err != nil {
				l.addf("lcp-element", "forbid regex: %v", err)
				continue
			}
			rule.lcpForbidRe = append(rule.lcpForbidRe, re)
		}
		for _, tag := range rule.LCPElement.AllowTags {
			if strings.TrimSpace(tag) == "" {
				l.addf("lcp-element", "allow-tags must not be empty")
			}
		}
	}
	rule.shiftForbidRe = nil
	for _, pattern := range rule.ForbidShift {
		re, err := regexp.Compile(pattern)
		if err != nil {
			l.addf("forbid-shift", "regex: %v", err)
			continue
		}
		rule.shiftForbidRe = append(rule.shiftForbidRe, re)
	}
	for _, entry := range rule.AllowOrigins {
		switch {
		case strings.TrimSpace(entry) == "":
			l.addf("allow-origins", "allow-origins must not have an empty entry")
		case !strings.Contains(entry, "://") && !globOK(entry):
			l.addf("allow-origins", "invalid glob %q", entry)
		}
	}
	if rule.MaxDuplicateDownloads != nil && *rule.MaxDuplicateDownloads < 0 {
		l.addf("max-duplicate-downloads", "max-duplicate-downloads must not be negative")
	}
	hasBudget := len(rule.AllowOrigins) > 0 || rule.MaxDuplicateDownloads != nil || rule.MaxLCP != nil || rule.MaxFCP != nil || rule.MaxTBT != nil || rule.MaxLCPWorst != nil ||
		rule.MaxTask != nil || rule.MaxCLS != nil || rule.MinScore != nil || rule.LCPElement != nil || len(rule.ForbidShift) > 0
	if !hasBudget {
		l.addf("", "web-vitals rule needs a budget: one of max-lcp, max-fcp, max-tbt, max-cls, min-score, max-lcp-worst, max-task, lcp-element, forbid-shift, allow-origins, max-duplicate-downloads")
	}
}

func lintTTFB(rule *Rule, l *linter) {
	lintSelection(rule, l)
	if rule.MaxTTFB == nil {
		l.addf("", "ttfb rule needs max-ttfb")
	}
	if rule.Percentile != nil && (*rule.Percentile < 1 || *rule.Percentile > 100) {
		l.addf("percentile", "percentile is 1 to 100")
	}
	if rule.Requests != nil && *rule.Requests < 5 {
		l.addf("requests", "requests must be at least 5")
	}
	if rule.Warmup != nil && *rule.Warmup < 0 {
		l.addf("warmup", "warmup must not be negative")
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

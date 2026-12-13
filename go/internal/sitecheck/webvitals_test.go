package sitecheck

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWebVitalsExample(t *testing.T) {
	r, err := LoadFile("../../../docs/web-vitals.checks.yaml")
	require.NoError(t, err)

	got := map[string]string{}
	for _, rule := range r.Active() {
		got[rule.ID] = rule.Type
	}
	assert.Equal(t, map[string]string{
		"home-vitals-mobile": "web-vitals", "home-vitals-desktop": "web-vitals",
		"listing-vitals": "web-vitals", "home-network": "web-vitals", "server-response": "ttfb",
		"no-unused-preload": "console", "font-display": "subresource",
	}, got)

	pages := []string{"https://www.example.com/", "https://www.example.com/fr/c/b", "https://www.example.com/de/c/z", "https://www.example.com/de/c/a"}
	targets := r.SelectPages("web-vitals", pages)
	type pick struct{ rule, url, factor string }
	picks := make([]pick, 0, len(targets))
	for _, target := range targets {
		picks = append(picks, pick{target.Rule, target.URL, target.VitalsPlan().FormFactor})
	}
	assert.Equal(t, []pick{
		{"home-vitals-mobile", "https://www.example.com/", "mobile"},
		{"home-vitals-desktop", "https://www.example.com/", "desktop"},
		{"listing-vitals", "https://www.example.com/de/c/a", "mobile"},
		{"listing-vitals", "https://www.example.com/fr/c/b", "mobile"},
		{"home-network", "https://www.example.com/", "mobile"},
	}, picks, "one listing page per language")
	assert.Equal(t, 5, targets[0].VitalsPlan().Runs)

	_, wrong := targets[0].CheckVersion("11.7.1")
	assert.True(t, wrong, "the example pins a major version")

	ttfb := r.SelectPages("ttfb", pages)
	require.NotEmpty(t, ttfb)
	requests, warmup := ttfb[0].TTFBPlan()
	assert.Equal(t, 20, requests)
	assert.Equal(t, 1, warmup)
	for i := range r.List {
		if r.List[i].ID == "server-response" {
			assert.Equal(t, 800*time.Millisecond, *r.List[i].MaxTTFB)
		}
	}

	network := targets[len(targets)-1]
	assert.Equal(t, 1, network.VitalsPlan().Runs, "shares the audit of the other home rules")
	assert.Equal(t, []string{"no-unused-preload"}, func() (ids []string) {
		for _, c := range r.SelectPages("console", pages) {
			if len(ids) == 0 || ids[len(ids)-1] != c.Rule {
				ids = append(ids, c.Rule)
			}
		}
		return
	}())
}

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
		"listing-vitals": "web-vitals", "server-response": "ttfb",
	}, got)

	pages := []string{"https://www.example.com/", "https://www.example.com/fr/c/b", "https://www.example.com/de/c/z", "https://www.example.com/de/c/a"}
	targets := r.SelectPages("web-vitals", pages)
	type pick struct{ rule, url, factor string }
	var picks []pick
	for _, target := range targets {
		picks = append(picks, pick{target.Rule, target.URL, target.VitalsPlan().FormFactor})
	}
	assert.Equal(t, []pick{
		{"home-vitals-mobile", "https://www.example.com/", "mobile"},
		{"home-vitals-desktop", "https://www.example.com/", "desktop"},
		{"listing-vitals", "https://www.example.com/de/c/a", "mobile"},
		{"listing-vitals", "https://www.example.com/fr/c/b", "mobile"},
	}, picks, "one listing page per language")
	assert.Equal(t, 5, targets[0].VitalsPlan().Runs)

	_, wrong := targets[0].CheckVersion("11.7.1")
	assert.True(t, wrong, "the example pins a major version")

	ttfb := r.SelectPages("ttfb", pages)
	require.NotEmpty(t, ttfb)
	requests, warmup := ttfb[0].TTFBPlan()
	assert.Equal(t, 20, requests)
	assert.Equal(t, 1, warmup)
	assert.Equal(t, 800*time.Millisecond, *r.List[3].MaxTTFB)
}

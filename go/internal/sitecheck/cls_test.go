package sitecheck

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCLSExample(t *testing.T) {
	r, err := LoadFile("../../../docs/cls.checks.yaml")
	require.NoError(t, err)

	got := map[string]string{}
	for _, rule := range r.Active() {
		got[rule.ID] = rule.Type
	}
	assert.Equal(t, map[string]string{
		"media-reserves-space": "count", "banner-slot-is-server-rendered": "rendered",
		"font-display-swaps": "subresource", "cls-mobile": "web-vitals",
		"cls-desktop": "web-vitals", "cls-needs-a-cause": "web-vitals",
	}, got)

	pageURL, err := url.Parse("https://www.example.com/de/c/shoes")
	require.NoError(t, err)

	broken := parseDoc(t, `<html><body>
<img src="a.jpg" width="10" height="10"><img src="b.jpg"><img src="c.jpg" style="aspect-ratio: 4/3">
<video src="v.mp4"></video><video src="w.mp4" width="3" height="2"></video>
</body></html>`)
	var media []string
	for _, f := range r.CheckDocument(broken, pageURL).Findings {
		media = append(media, f.Rule+": "+f.Message)
	}
	require.Len(t, media, 1)
	assert.Contains(t, media[0], "media-reserves-space: 2 ×")

	clean := parseDoc(t, `<html><body><img src="a.jpg" width="10" height="10"><video src="w.mp4" style="aspect-ratio: 16/9"></video></body></html>`)
	assert.Empty(t, r.CheckDocument(clean, pageURL).Findings)

	pages := []string{
		"https://www.example.com/de/c/a", "https://www.example.com/de/c/b",
		"https://www.example.com/fr/c/a", "https://www.example.com/it/c/a", "https://www.example.com/",
	}
	perRule := map[string][]string{}
	for _, target := range r.SelectPages("web-vitals", pages) {
		perRule[target.Rule] = append(perRule[target.Rule], target.URL)
	}
	assert.Equal(t, []string{
		"https://www.example.com/de/c/a", "https://www.example.com/fr/c/a", "https://www.example.com/it/c/a",
	}, perRule["cls-mobile"], "one listing per language")
	assert.Equal(t, perRule["cls-mobile"], perRule["cls-desktop"])
}

package sitecheck

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStructureExample(t *testing.T) {
	r, err := LoadFile("../../../docs/structure.checks.yaml")
	require.NoError(t, err)

	ids := make([]string, 0, len(r.Active()))
	for _, rule := range r.Active() {
		ids = append(ids, rule.ID)
	}
	assert.Equal(t, []string{
		"nav-link-has-href", "nav-link-not-placeholder", "nav-link-follows", "nav-once",
		"nav-element-budget", "nav-size-budget", "nav-nesting-follows-urls",
		"nav-links-same-across-languages", "nav-links-in-raw-html",
	}, ids)

	pageURL, err := url.Parse("https://www.example.com/de")
	require.NoError(t, err)

	broken := parseDoc(t, `<html><body><nav><ul>
<li><a>no href</a></li>
<li><a href="#">placeholder</a></li>
<li><a href="/de/women" rel="nofollow">women</a><ul><li><a href="/de/men/shoes">shoes</a></li></ul></li>
</ul></nav></body></html>`)
	failed := map[string]bool{}
	for _, f := range r.CheckDocument(broken, pageURL).Findings {
		failed[f.Rule] = true
	}
	assert.Equal(t, map[string]bool{
		"nav-link-has-href": true, "nav-link-not-placeholder": true,
		"nav-link-follows": true, "nav-nesting-follows-urls": true,
	}, failed)

	clean := parseDoc(t, `<html><body><nav><ul>
<li><a href="/de/women">women</a><ul><li><a href="/de/women/shoes">shoes</a></li></ul></li>
</ul></nav></body></html>`)
	assert.Empty(t, r.CheckDocument(clean, pageURL).Findings)
}

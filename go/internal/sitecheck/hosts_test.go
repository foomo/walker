package sitecheck

import (
	"net/url"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const hostRule = "rules:\n  - id: tls\n    type: tls\n    accept: ['1.2']\n"

func parseDoc(t *testing.T, html string) *goquery.Document {
	t.Helper()
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	require.NoError(t, err)
	return doc
}

func TestHostsOf(t *testing.T) {
	r := mustLoad(t, hostRule)
	page, _ := url.Parse("https://www.shop.test/")
	ev := evidence(hop("http://shop.test/", 301), hop("https://www.shop.test/", 200))
	doc := parseDoc(t, `<html><head>
<link rel="stylesheet" href="http://static.shop.test/a.css">
<link rel="stylesheet" href="https://css.shop.test/a.css">
<link rel="canonical" href="https://canonical.shop.test/">
<script src="//cdn.other.com/x.js"></script></head><body>
<img src="https://img.shop.test/a.jpg" srcset="https://IMG2.shop.test/b.jpg 2x">
<img src="https://port.shop.test:8443/a.png"><img src="https://default.shop.test:443/a.png">
<a href="https://nav.shop.test/">nav</a></body></html>`)

	assert.Equal(t, []string{
		"cdn.other.com", "css.shop.test", "default.shop.test", "img.shop.test", "img2.shop.test", "port.shop.test:8443", "www.shop.test",
	}, r.HostsOf(&ev, doc, page), "https hosts of the hops and the subresources, no links, no http, no canonical")
}

func TestHostsOfWithoutADocument(t *testing.T) {
	r := mustLoad(t, hostRule)
	ev := evidence(hop("https://a.test/", 200))
	assert.Equal(t, []string{"a.test"}, r.HostsOf(&ev, nil, nil))
	assert.Nil(t, r.HostsOf(nil, nil, nil))
}

func TestHostsOfNeedsHostRules(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: a\n    type: status\n    expect: 200\n")
	ev := evidence(hop("https://a.test/", 200))
	assert.Nil(t, r.HostsOf(&ev, nil, nil), "nothing to probe, nothing to collect")
}

func TestOwnsHost(t *testing.T) {
	r := mustLoad(t, "ownhosts: [shop.test, '*.shop.test']\n"+hostRule)
	assert.True(t, r.OwnsHost("shop.test"))
	assert.True(t, r.OwnsHost("www.shop.test"))
	assert.True(t, r.OwnsHost("img.shop.test:8443"))
	assert.True(t, r.OwnsHost("A.SHOP.TEST"))
	assert.False(t, r.OwnsHost("shop.test.evil.com"))
	assert.False(t, r.OwnsHost("cdn.other.com"))
	assert.False(t, mustLoad(t, hostRule).OwnsHost("shop.test"), "no ownhosts, nothing is ours")
}

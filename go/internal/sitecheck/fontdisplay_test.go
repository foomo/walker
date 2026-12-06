package sitecheck

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const fontRule = `
rules:
  - id: f
    type: subresource
    check: font-display
    select: ['link[rel=stylesheet]']
    attr: href
    %s
`

func fontTarget(t *testing.T, extra string) SubresourceTarget {
	t.Helper()
	r := mustLoad(t, strings.Replace(fontRule, "%s", extra, 1))
	pageURL := mustURL(t, "https://www.example.com/")
	doc := parseDoc(t, `<html><head><link rel="stylesheet" href="/_next/static/app.css"></head></html>`)
	targets := r.SelectSubresources([]PageRefs{{Page: pageURL.String(), Refs: r.CollectSubresources(doc, pageURL)}})
	require.Len(t, targets, 1)
	return targets[0]
}

func checkCSS(t *testing.T, extra, css string, headers ...string) []string {
	t.Helper()
	tg := fontTarget(t, extra)
	headers = append([]string{"Content-Type: text/css"}, headers...)
	var out []string
	for _, f := range tg.CheckSubresource(evidence(hop("https://www.example.com/_next/static/app.css", 200, headers...)), []byte(css)) {
		out = append(out, f.Message)
	}
	return out
}

func TestFontDisplay(t *testing.T) {
	assert.True(t, fontTarget(t, "").NeedsBody())

	good := `@font-face{font-family:"Inter";src:url(/i.woff2) format("woff2");font-display:swap}
@font-face { font-family: Serif; src: url(/s.woff2); font-display: optional !important; }`
	assert.Empty(t, checkCSS(t, "", good))

	assert.Equal(t, []string{
		`@font-face "Inter" has no font-display, want swap, optional or fallback`,
		`@font-face "Mono": font-display is block, want swap, optional or fallback`,
	}, checkCSS(t, "", `
@font-face{font-family:"Inter";src:url(/i.woff2)}
@font-face{font-family:'Mono';font-display:block;src:url(/m.woff2)}
@font-face{font-family:Ok;font-display:fallback;src:url(/o.woff2)}`))

	assert.Equal(t, []string{`@font-face "A": font-display is swap, want optional`}, checkCSS(t, "font-display: [optional]", `@font-face{font-family:A;font-display:swap;src:url(a.woff2)}`))
}

func TestFontDisplayReadsCSSAsItIsShipped(t *testing.T) {
	data := `@font-face{font-family:Inter;src:url(data:font/woff2;base64,AAAA) format("woff2");font-display:swap}`
	assert.Empty(t, checkCSS(t, "", data), "a ; inside url() does not end the declaration")

	commented := `/* @font-face{font-family:X;src:url(x)} */ h1{color:red}`
	assert.Empty(t, checkCSS(t, "", commented))

	nested := `@media (min-width:1px){@font-face{font-family:M;src:url(m.woff2)}}`
	assert.Equal(t, []string{`@font-face "M" has no font-display, want swap, optional or fallback`}, checkCSS(t, "", nested))

	assert.Empty(t, checkCSS(t, "", `body{margin:0}`), "a stylesheet without fonts is fine")
	assert.Equal(t, []string{`@font-face (unnamed) has no font-display, want swap, optional or fallback`}, checkCSS(t, "", `@font-face{src:url(x.woff2)}`))
}

func TestFontDisplayNeedsAStylesheet(t *testing.T) {
	tg := fontTarget(t, "")
	findings := tg.CheckSubresource(evidence(hop("https://www.example.com/_next/static/app.css", 200, "Content-Type: text/html")), []byte("<html>"))
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, `not a stylesheet: content type "text/html"`)
	assert.Empty(t, tg.CheckSubresource(evidence(hop("https://www.example.com/_next/static/app.css", 404, "Content-Type: text/html")), nil), "a status rule judges a missing file")
}

func TestFontDisplayLint(t *testing.T) {
	_, err := Load([]byte("rules:\n  - id: f\n    type: subresource\n    check: font-display\n    select: [link]\n    font-display: [swap, quick]\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "font-display")
	_, err = Load([]byte("rules:\n  - id: f\n    type: status\n    expect: \"200\"\n    font-display: [swap]\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "font-display")
}

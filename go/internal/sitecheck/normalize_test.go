package sitecheck

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeLocale(t *testing.T) {
	assert.Equal(t, "de_CH", normalize("de-ch", StringList{"locale"}))
	assert.Equal(t, "de_CH", normalize("DE_ch", StringList{"locale"}))
	assert.Equal(t, "fr", normalize("fr", StringList{"locale"}))
}

func TestNormalizeURL(t *testing.T) {
	modes := StringList{"url"}
	assert.Equal(t, "https://www.example.com/a~?x=1", normalize("HTTPS://WWW.Example.com:443/a%7e?x=1#f", modes))
	assert.Equal(t, "/rel/path", normalize("/rel/path", modes))
	assert.Equal(t, normalize("https://www.example.com:443/a%c3%bc", modes), normalize("https://WWW.example.com/a%C3%BC", modes))
}

func TestFold(t *testing.T) {
	assert.Equal(t, fold("Für"), fold("fuer"))
	assert.Equal(t, fold("fuer"), fold("Fur"))
	assert.Equal(t, "weiss", fold("Weiß"))
	assert.Equal(t, "cafe", fold("Café"))
	assert.NotEqual(t, fold("Schwarz"), fold("Weiss"))
}

func TestNormalizeFoldMode(t *testing.T) {
	assert.Equal(t, "schuhe fur damen", normalize("Schuhe  für Damen", StringList{"fold"}))
}

func TestSourceRawKeepsWhitespace(t *testing.T) {
	doc := parseDoc(t, "<html><head><title>a  b</title></head></html>")
	assert.Equal(t, "a b", compiledSource(t, Source{Select: "title", Text: true}).values(doc, true)[0].raw)
	assert.Equal(t, "a  b", compiledSource(t, Source{Select: "title", Text: true, Raw: true}).values(doc, true)[0].raw)
}

func compiledSource(t *testing.T, s Source) Source {
	t.Helper()
	var ok bool
	s.sel, ok = compileSelector(s.selector())
	require.True(t, ok)
	return s
}

func TestSourceMap(t *testing.T) {
	doc := parseDoc(t, `<html><head><meta name="a" content="https://schema.org/OutOfStock"><meta name="a" content="https://schema.org/InStock"></head></html>`)
	s := compiledSource(t, Source{Select: "meta[name=a]", Attr: "content", Map: map[string]string{"https://schema.org/OutOfStock": "out of stock"}})
	var got []string
	for _, v := range s.values(doc, true) {
		got = append(got, v.raw)
	}
	assert.Equal(t, []string{"out of stock", "https://schema.org/InStock"}, got)

	s.Regex = `([A-Za-z]+)$`
	s.Map = map[string]string{"OutOfStock": "out of stock"}
	s.re = regexp.MustCompile(s.Regex)
	got = nil
	for _, v := range s.values(doc, true) {
		got = append(got, v.raw)
	}
	assert.Equal(t, []string{"out of stock", "InStock"}, got)
}

func TestLintSourceRaw(t *testing.T) {
	_, err := Load([]byte("rules:\n  - {id: e, type: equal, sources: [{select: meta, attr: content, raw: true}, {select: title, text: true}]}\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "raw is only for text sources")
}

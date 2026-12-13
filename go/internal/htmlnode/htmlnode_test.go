package htmlnode

import (
	"strings"
	"testing"

	"github.com/andybalholm/cascadia"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"
)

func TestLocator(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<html><body><main><p>a</p><div><p id="b" hidden>b</p></div><p>c</p></main></body></html>`))
	require.NoError(t, err)
	for selector, want := range map[string]string{
		"main":       "html > body > main",
		"#b":         "html > body > main > div > p",
		"main > p":   "html > body > main > p:nth-of-type(1)",
		"div + p":    "html > body > main > p:nth-of-type(2)",
		"main > div": "html > body > main > div",
	} {
		n := cascadia.MustCompile(selector).MatchFirst(doc)
		require.NotNil(t, n, selector)
		assert.Equal(t, want, Locator(n), selector)
		assert.Same(t, n, cascadia.MustCompile(Locator(n)).MatchFirst(doc), selector)
	}
	assert.Empty(t, Locator(doc))
}

func TestAttr(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<p id="b" hidden>b</p>`))
	require.NoError(t, err)
	p := cascadia.MustCompile("p").MatchFirst(doc)

	val, ok := LookupAttr(p, "hidden")
	assert.Empty(t, val)
	assert.True(t, ok)
	_, ok = LookupAttr(p, "class")
	assert.False(t, ok)

	assert.Equal(t, "b", Attr(p, "id"))
	assert.Empty(t, Attr(p, "class"))
	assert.True(t, HasAttr(p, "hidden"))
	assert.False(t, HasAttr(p, "class"))
}

func TestNormalizeSpace(t *testing.T) {
	assert.Equal(t, "a b c", NormalizeSpace("  a\n\tb   c "))
	assert.Empty(t, NormalizeSpace(" \n "))
}

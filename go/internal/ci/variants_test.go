package ci

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExpandVariants(t *testing.T) {
	t.Run("nothing asked leaves the targets", func(t *testing.T) {
		out, err := ExpandVariants([]string{"https://www.example.com/de/damen"}, Variants{})
		require.NoError(t, err)
		assert.Equal(t, []string{"https://www.example.com/de/damen"}, out)
	})

	t.Run("scheme and host", func(t *testing.T) {
		out, err := ExpandVariants([]string{"https://www.example.com/de?a=B%2fc"}, Variants{Scheme: true, Hosts: []string{"example.com"}})
		require.NoError(t, err)
		assert.Equal(t, []string{
			"https://www.example.com/de?a=B%2fc",
			"https://example.com/de?a=B%2fc",
			"http://www.example.com/de?a=B%2fc",
			"http://example.com/de?a=B%2fc",
		}, out)
	})

	t.Run("case and trailing slash", func(t *testing.T) {
		out, err := ExpandVariants([]string{"https://www.example.com/de/damen/schuhe"}, Variants{Case: true, TrailingSlash: true})
		require.NoError(t, err)
		assert.Equal(t, []string{
			"https://www.example.com/de/damen/schuhe",
			"https://www.example.com/de/damen/schuhe/",
			"https://www.example.com/DE/DAMEN/SCHUHE",
			"https://www.example.com/DE/DAMEN/SCHUHE/",
			"https://www.example.com/De/Damen/Schuhe",
			"https://www.example.com/De/Damen/Schuhe/",
		}, out)
	})

	t.Run("escapes keep their bytes and the root keeps its slash", func(t *testing.T) {
		out, err := ExpandVariants([]string{"https://www.example.com/a%c3%bcb", "https://www.example.com/"}, Variants{Case: true, TrailingSlash: true})
		require.NoError(t, err)
		assert.Contains(t, out, "https://www.example.com/A%c3%bcB")
		assert.Contains(t, out, "https://www.example.com/A%c3%bcB/")
		assert.Contains(t, out, "https://www.example.com/A%c3%bcb")
		assert.Equal(t, 1, countOf(out, "https://www.example.com/"))
		assert.NotContains(t, out, "https://www.example.com//")
	})

	t.Run("a variant that equals another is listed once", func(t *testing.T) {
		out, err := ExpandVariants([]string{"https://www.example.com/de/", "https://www.example.com/de"}, Variants{TrailingSlash: true})
		require.NoError(t, err)
		assert.Equal(t, []string{"https://www.example.com/de/", "https://www.example.com/de"}, out)
	})

	t.Run("query reverses the parameters of a target that has some", func(t *testing.T) {
		out, err := ExpandVariants([]string{"https://www.example.com/damen?a=1&b=2", "https://www.example.com/herren"}, Variants{Query: true})
		require.NoError(t, err)
		assert.Equal(t, []string{
			"https://www.example.com/damen?a=1&b=2",
			"https://www.example.com/damen?b=2&a=1",
			"https://www.example.com/herren",
		}, out)
	})

	t.Run("one parameter has nothing to reverse", func(t *testing.T) {
		out, err := ExpandVariants([]string{"https://www.example.com/damen?a=1"}, Variants{Query: true})
		require.NoError(t, err)
		assert.Equal(t, []string{"https://www.example.com/damen?a=1"}, out)
	})

	t.Run("a noise parameter is appended to every target", func(t *testing.T) {
		out, err := ExpandVariants([]string{"https://www.example.com/damen", "https://www.example.com/damen?a=1&b=2"}, Variants{Noise: []string{"gclid=1"}})
		require.NoError(t, err)
		assert.Equal(t, []string{
			"https://www.example.com/damen",
			"https://www.example.com/damen?gclid=1",
			"https://www.example.com/damen?a=1&b=2",
			"https://www.example.com/damen?a=1&b=2&gclid=1",
		}, out)
	})

	t.Run("noise parameters are separate variants and combine with the others", func(t *testing.T) {
		out, err := ExpandVariants([]string{"https://www.example.com/de/damen?a=1&b=2"}, Variants{Query: true, Noise: []string{"gclid=1", "utm_source=x"}, TrailingSlash: true})
		require.NoError(t, err)
		assert.Equal(t, []string{
			"https://www.example.com/de/damen?a=1&b=2",
			"https://www.example.com/de/damen/?a=1&b=2",
			"https://www.example.com/de/damen?b=2&a=1",
			"https://www.example.com/de/damen/?b=2&a=1",
			"https://www.example.com/de/damen?a=1&b=2&gclid=1",
			"https://www.example.com/de/damen/?a=1&b=2&gclid=1",
			"https://www.example.com/de/damen?b=2&a=1&gclid=1",
			"https://www.example.com/de/damen/?b=2&a=1&gclid=1",
			"https://www.example.com/de/damen?a=1&b=2&utm_source=x",
			"https://www.example.com/de/damen/?a=1&b=2&utm_source=x",
			"https://www.example.com/de/damen?b=2&a=1&utm_source=x",
			"https://www.example.com/de/damen/?b=2&a=1&utm_source=x",
		}, out)
	})

	t.Run("the spelling of the parameters is kept", func(t *testing.T) {
		out, err := ExpandVariants([]string{"https://www.example.com/s?q=a%20b&x=c%2Fd"}, Variants{Query: true})
		require.NoError(t, err)
		assert.Equal(t, []string{"https://www.example.com/s?q=a%20b&x=c%2Fd", "https://www.example.com/s?x=c%2Fd&q=a%20b"}, out)
	})

	t.Run("targets must be urls", func(t *testing.T) {
		_, err := ExpandVariants([]string{"/de"}, Variants{Scheme: true})
		assert.Error(t, err)
	})
}

func TestParseVariants(t *testing.T) {
	v, err := ParseVariants("scheme, case,slash,host=example.com,host=other.com")
	require.NoError(t, err)
	assert.Equal(t, Variants{Scheme: true, Case: true, TrailingSlash: true, Hosts: []string{"example.com", "other.com"}}, v)

	v, err = ParseVariants("query,query=gclid=1,query=utm_source=x")
	require.NoError(t, err)
	assert.Equal(t, Variants{Query: true, Noise: []string{"gclid=1", "utm_source=x"}}, v)

	v, err = ParseVariants("")
	require.NoError(t, err)
	assert.Equal(t, Variants{}, v)

	for _, bad := range []string{"cases", "host=", "host", "query=", "queries"} {
		_, err = ParseVariants(bad)
		assert.Error(t, err, bad)
	}
}

func countOf(list []string, s string) int {
	n := 0
	for _, e := range list {
		if e == s {
			n++
		}
	}
	return n
}

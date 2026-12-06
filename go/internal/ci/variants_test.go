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

	t.Run("targets must be urls", func(t *testing.T) {
		_, err := ExpandVariants([]string{"/de"}, Variants{Scheme: true})
		assert.Error(t, err)
	})
}

func TestParseVariants(t *testing.T) {
	v, err := ParseVariants("scheme, case,slash,host=example.com,host=other.com")
	require.NoError(t, err)
	assert.Equal(t, Variants{Scheme: true, Case: true, TrailingSlash: true, Hosts: []string{"example.com", "other.com"}}, v)

	v, err = ParseVariants("")
	require.NoError(t, err)
	assert.Equal(t, Variants{}, v)

	for _, bad := range []string{"cases", "host=", "host"} {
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

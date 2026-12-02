package ci

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolvePaths(t *testing.T) {
	for _, base := range []string{"https://preview.example.com", "https://preview.example.com/"} {
		got, err := ResolvePaths(base, []string{"/", "/product/1?a=b"})
		require.NoError(t, err)
		assert.Equal(t, []string{"https://preview.example.com/", "https://preview.example.com/product/1?a=b"}, got)
	}
}

func TestResolvePathsRejectsWhatIsNotAPath(t *testing.T) {
	for _, target := range []string{"https://other.example.com/", "product/1", "//other.example.com/", "page.html", ""} {
		_, err := ResolvePaths("https://preview.example.com", []string{"/ok", target})
		assert.Error(t, err, target)
	}
}

func TestResolvePathsNeedsASchemeAndHost(t *testing.T) {
	for _, base := range []string{"", "preview.example.com", "ftp://preview.example.com", "https://preview.example.com/review-42", "https://preview.example.com/?t=1"} {
		_, err := ResolvePaths(base, nil)
		assert.Error(t, err, base)
	}
}

func TestResolveProbe(t *testing.T) {
	assert.Equal(t, "https://preview.example.com/sitemap.xml", ResolveProbe("https://preview.example.com/", "/sitemap.xml"))
	assert.Equal(t, "https://www.example.com/sitemap.xml", ResolveProbe("https://preview.example.com", "https://www.example.com/sitemap.xml"))
	assert.Equal(t, "/sitemap.xml", ResolveProbe("", "/sitemap.xml"))
}

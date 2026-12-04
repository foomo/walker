package sitecheck

import (
	"net/url"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func listFile(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, "list.txt", content)
	return filepath.Join(dir, "list.txt")
}

func mustParse(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	require.NoError(t, err)
	return u
}

func TestReadURLList(t *testing.T) {
	path := listFile(t, "# categories\n\n  /de/damen  \nhttps://x/c/a\n\t# another\n/de/herren?page=2\n")
	l, err := readURLList(path)
	require.NoError(t, err)
	assert.Equal(t, []string{"/de/damen", "https://x/c/a", "/de/herren?page=2"}, l.entries)
}

func TestReadURLListEmptyIsAnError(t *testing.T) {
	_, err := readURLList(listFile(t, "# nothing\n\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "empty")
}

func TestURLListContains(t *testing.T) {
	l, err := readURLList(listFile(t, "https://x/c/a\n/c/b\n/c/q?page=2\n"))
	require.NoError(t, err)
	for url, want := range map[string]bool{
		"https://x/c/a":        true,
		"https://x/c/a/":       false,
		"https://y/c/a":        false,
		"https://x/c/b":        true,
		"https://y/c/b":        false,
		"https://x/c/b?page=2": false,
		"https://x/c/q?page=2": true,
		"https://x/c/q":        false,
		"https://x/c/other":    false,
	} {
		assert.Equal(t, want, l.contains(mustParse(t, url), mustParse(t, "https://x/page")), url)
	}
}

func TestURLListURLs(t *testing.T) {
	l, err := readURLList(listFile(t, "/c/b\nhttps://y/c/c\n"))
	require.NoError(t, err)
	var got []string
	for _, u := range l.urls(mustParse(t, "https://x/de")) {
		got = append(got, u.String())
	}
	assert.Equal(t, []string{"https://x/c/b", "https://y/c/c"}, got)
}

func TestReadURLListRejectsMalformedLines(t *testing.T) {
	for _, line := range []string{"de/herren", "//x/proto", "ftp://x/a", "https:///nohost", "mailto:a@example.com"} {
		_, err := readURLList(listFile(t, "/ok\n"+line+"\n"))
		require.Error(t, err, line)
		assert.Contains(t, err.Error(), line)
	}
}

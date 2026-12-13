package sitecheck

import (
	"path/filepath"
	"testing"

	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func urlsFileRules(t *testing.T) *Rules {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, "categories.txt", "/c/a\n/c/b\nhttps://x/c/c\n")
	writeFile(t, dir, "checks.yaml", "rules:\n  - {id: listed, type: linked-from, urls-file: categories.txt, select: ['nav a[href]']}\n")
	r, err := LoadFile(filepath.Join(dir, "checks.yaml"))
	require.NoError(t, err)
	return r
}

func listedPage(page string, linked ...string) PageLinks {
	return PageLinks{Page: page, Sets: []vo.LinkSet{{Rule: "listed", URLs: linked}}}
}

func TestLinkedFromURLsFile(t *testing.T) {
	got := urlsFileRules(t).CheckLinkedFrom([]PageLinks{
		listedPage("https://x/c/a", "https://x/c/c"),
		listedPage("https://x/", "https://x/c/a", "https://x/c/b"),
	})
	for page, o := range got {
		assert.Empty(t, o.Findings, page)
	}
	assert.Equal(t, []string{"listed"}, got["https://x/"].Ran, "the first page in sorted order")
	assert.Empty(t, got["https://x/c/a"].Ran)
}

func TestLinkedFromURLsFileMissing(t *testing.T) {
	got := urlsFileRules(t).CheckLinkedFrom([]PageLinks{
		listedPage("https://x/c/a", "https://x/c/c"),
		listedPage("https://x/", "https://x/c/a"),
	})
	require.Len(t, got["https://x/"].Findings, 1)
	assert.Equal(t, "listed url https://x/c/b is not linked from any page", got["https://x/"].Findings[0].Message)
	assert.Empty(t, got["https://x/c/a"].Findings)
}

func TestLinkedFromURLsFileSelfLinkDoesNotCount(t *testing.T) {
	got := urlsFileRules(t).CheckLinkedFrom([]PageLinks{
		listedPage("https://x/", "https://x/c/a", "https://x/c/c"),
		listedPage("https://x/c/b", "https://x/c/b"),
	})
	require.Len(t, got["https://x/"].Findings, 1)
	assert.Contains(t, got["https://x/"].Findings[0].Message, "https://x/c/b")
}

func TestLinkedFromURLsFileNotLoaded(t *testing.T) {
	r := mustLoad(t, "rules:\n  - {id: listed, type: linked-from, urls-file: categories.txt}\n")
	got := r.CheckLinkedFrom([]PageLinks{listedPage("https://x/")})
	require.Len(t, got["https://x/"].Findings, 1)
	assert.Contains(t, got["https://x/"].Findings[0].Message, "list was not loaded")
}

func TestLintLinkedFromURLsFile(t *testing.T) {
	for name, tc := range map[string]struct{ rule, want string }{
		"with match": {"{id: a, type: linked-from, urls-file: l.txt, match: '^x'}", "exclusive"},
		"with from":  {"{id: a, type: linked-from, urls-file: l.txt, from: 'x'}", "exclusive"},
		"neither":    {"{id: a, type: linked-from}", "urls-file"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte("rules:\n  - " + tc.rule + "\n"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
	_, err := Load([]byte("rules:\n  - {id: a, type: linked-from, urls-file: l.txt}\n"))
	assert.NoError(t, err)
}

func TestLinkedFromParentIsNoURL(t *testing.T) {
	r := mustLoad(t, "rules:\n  - {id: parent, type: linked-from, match: '^https://x/c/(.+)$', from: 'https://x/%zz/$1'}\n")
	page := "https://x/c/a"
	got := r.CheckLinkedFrom([]PageLinks{{Page: page, Sets: []vo.LinkSet{{Rule: "parent"}}}})
	require.Len(t, got[page].Findings, 1)
	assert.Equal(t, "its parent https://x/%zz/a is not part of the run, the link cannot be checked", got[page].Findings[0].Message)
}

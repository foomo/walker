package sitecheck

import (
	"fmt"
	"math/rand"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func navPage(n int) string {
	rnd := rand.New(rand.NewSource(1))
	var b strings.Builder
	b.WriteString("<html><body><nav><ul>")
	for range n {
		v := rnd.Int63()
		fmt.Fprintf(&b, `<li><a href="/c/%x">%x</a></li>`, v, v)
	}
	b.WriteString("</ul></nav><main><p>hello</p></main></body></html>")
	return b.String()
}

func sizeFindings(t *testing.T, rule, html string) ([]string, bool) {
	t.Helper()
	r := mustLoad(t, "rules:\n  - "+rule+"\n")
	pageURL, err := url.Parse("https://www.example.com/de")
	require.NoError(t, err)
	findings, ran := r.List[0].checkSize(parseDoc(t, html), pageURL)
	msgs := make([]string, 0, len(findings))
	for _, f := range findings {
		msgs = append(msgs, f.Message)
	}
	return msgs, ran
}

func TestSizeFindsBudgetBreak(t *testing.T) {
	msgs, ran := sizeFindings(t, "{id: nav-size, type: size, select: [nav], max-bytes: 500}", navPage(200))
	assert.True(t, ran)
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0], "nav")
	assert.Contains(t, msgs[0], "gzip, at most")

	msgs, ran = sizeFindings(t, "{id: nav-size, type: size, select: [nav], max-bytes: 1000000}", navPage(200))
	assert.True(t, ran)
	assert.Empty(t, msgs)
}

func TestSizeShare(t *testing.T) {
	msgs, _ := sizeFindings(t, "{id: nav-share, type: size, select: [nav], max-share: 1}", navPage(200))
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0], "% of the compressed document")

	msgs, _ = sizeFindings(t, "{id: nav-share, type: size, select: [nav], max-share: 100}", navPage(200))
	assert.Empty(t, msgs)
}

func TestSizeCountsNestedSelectionOnce(t *testing.T) {
	nested, _ := sizeFindings(t, `{id: nav-size, type: size, select: [nav, "nav li"], max-bytes: 500}`, navPage(200))
	plain, _ := sizeFindings(t, `{id: nav-size, type: size, select: [nav], max-bytes: 500}`, navPage(200))
	require.Len(t, plain, 1)
	require.Len(t, nested, 1)
	assert.Equal(t, strings.Replace(plain[0], "nav:", "nav, nav li:", 1), nested[0])
}

func TestSizeNothingSelected(t *testing.T) {
	msgs, ran := sizeFindings(t, "{id: nav-size, type: size, select: [aside], max-bytes: 1}", navPage(10))
	assert.Empty(t, msgs)
	assert.False(t, ran)
}

func TestLintSize(t *testing.T) {
	for name, tc := range map[string]struct{ rule, want string }{
		"no select":     {"{id: a, type: size, max-bytes: 10}", "select is required"},
		"no limit":      {"{id: a, type: size, select: [nav]}", "max-bytes or max-share"},
		"share zero":    {"{id: a, type: size, select: [nav], max-share: 0}", "max-share"},
		"share too big": {"{id: a, type: size, select: [nav], max-share: 101}", "max-share"},
		"bytes zero":    {"{id: a, type: size, select: [nav], max-bytes: 0}", "max-bytes"},
		"brotli":        {"{id: a, type: size, select: [nav], max-bytes: 10, compress: brotli}", "compress"},
		"bad selector":  {"{id: a, type: size, select: ['nav['], max-bytes: 10}", "invalid selector"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte("rules:\n  - " + tc.rule + "\n"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
	_, err := Load([]byte("rules:\n  - {id: a, type: size, select: [nav], max-bytes: 10, max-share: 50, compress: gzip}\n"))
	assert.NoError(t, err)
}

func TestSizeOverShareIsExact(t *testing.T) {
	assert.True(t, overShare(904, 1000, 90), "90.4% is above 90%")
	assert.False(t, overShare(900, 1000, 90))
	assert.False(t, overShare(10, 0, 90), "an empty document has no share")
}

func TestSizeLabelShowsBytes(t *testing.T) {
	assert.Equal(t, "20 B", sizeLabel(20))
	assert.Equal(t, "12.0 KB (12300 B)", sizeLabel(12300))
	assert.Equal(t, "12.0 KB (12288 B)", sizeLabel(12288))
}

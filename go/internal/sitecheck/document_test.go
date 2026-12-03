package sitecheck

import (
	"net/url"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func evaluateDocument(t *testing.T, r *Rules, page, html string) []vo.CheckFinding {
	t.Helper()
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	require.NoError(t, err)
	u, err := url.Parse(page)
	require.NoError(t, err)
	return r.EvaluateDocument(doc, u)
}

func messages(findings []vo.CheckFinding) []string {
	out := make([]string, len(findings))
	for i, f := range findings {
		out[i] = f.Message
	}
	return out
}

const mixedPage = `<html><head>
<link rel="stylesheet" href="http://cdn.example.com/a.css">
<link rel="canonical" href="http://www.example.com/">
<script src="//cdn.example.com/a.js"></script>
</head><body>
<img src="http://img.example.com/a.jpg" srcset="https://img.example.com/b.jpg 1x, http://img.example.com/c.jpg 2x">
<iframe src="http://pay.example.com/"></iframe>
<img src="http://www.w3.org/2000/svg">
<img src="/relative.png">
<a href="http://www.example.com/x">x</a>
</body></html>`

func TestSubresourceScheme(t *testing.T) {
	r := mustLoad(t, `
rules:
  - id: no-mixed-content
    tags: [Req-03.5]
    type: subresource-scheme
    forbid: http
    ignore: ["http://www.w3.org/"]
`)
	findings := evaluateDocument(t, r, "https://www.example.com/", mixedPage)
	msgs := messages(findings)
	assert.ElementsMatch(t, []string{
		"link href=http://cdn.example.com/a.css uses http",
		"img src=http://img.example.com/a.jpg uses http",
		"img srcset=http://img.example.com/c.jpg uses http",
		"iframe src=http://pay.example.com/ uses http",
	}, msgs)
	assert.Equal(t, []string{"Req-03.5"}, findings[0].Tags)
	assert.Equal(t, "https://www.example.com/", findings[0].URL)
}

func TestSubresourceScheme_RelativeReferencesTakeThePageScheme(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: a\n    type: subresource-scheme\n    forbid: http\n")
	html := `<img src="/a.png"><script src="//cdn.example.com/a.js"></script>`
	assert.Empty(t, evaluateDocument(t, r, "https://www.example.com/", html))
	assert.Len(t, evaluateDocument(t, r, "http://www.example.com/", html), 2)
}

func TestLinkScheme(t *testing.T) {
	r := mustLoad(t, "rules:\n  - id: links\n    type: link-scheme\n    forbid: http\n    severity: warning\n")
	findings := evaluateDocument(t, r, "https://www.example.com/", mixedPage)
	require.Len(t, findings, 1)
	assert.Equal(t, "a href=http://www.example.com/x uses http", findings[0].Message)
	assert.Equal(t, vo.ValidationLevelWarning, findings[0].Level)
}

func TestDocumentRulesFollowDecisions(t *testing.T) {
	r := mustLoad(t, "decisions: {strict: false}\nrules:\n  - id: a\n    type: subresource-scheme\n    forbid: http\n    enabled-if: strict\n")
	assert.Empty(t, evaluateDocument(t, r, "https://www.example.com/", mixedPage))
}

package sitecheck

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const imageRule = `
rules:
  - id: i
    type: subresource
    check: image
    select: ['meta[property="og:image"]']
    attr: content
    %s
`

const ogPage = `<html><head>
<meta property="og:image" content="https://cdn.example.com/og.png">
<meta property="og:image:width" content="1200">
<meta property="og:image:height" content="630">
</head></html>`

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))))
	return buf.Bytes()
}

func imageTargetOf(t *testing.T, extra, html string) SubresourceTarget {
	t.Helper()
	r := mustLoad(t, strings.Replace(imageRule, "%s", extra, 1))
	pageURL := mustURL(t, "https://www.example.com/p/1")
	targets := r.SelectSubresources([]PageRefs{{Page: pageURL.String(), Refs: r.CollectSubresources(parseDoc(t, html), pageURL)}})
	require.Len(t, targets, 1)
	return targets[0]
}

const declaredSizes = "declared-width: {select: 'meta[property=\"og:image:width\"]', attr: content}\n    declared-height: {select: 'meta[property=\"og:image:height\"]', attr: content}"

func TestCheckImageSizes(t *testing.T) {
	const imgURL = "https://cdn.example.com/og.png"
	check := func(extra, html string, w, h int) []string {
		tg := imageTargetOf(t, extra, html)
		var msgs []string
		for _, f := range tg.CheckSubresource(evidence(hop(imgURL, 200, "Content-Type: image/png")), pngOf(t, w, h)) {
			msgs = append(msgs, f.Message)
		}
		return msgs
	}
	assert.Empty(t, check("width: 1200\n    "+declaredSizes, ogPage, 1200, 630))

	msgs := check("width: 1000", ogPage, 1200, 630)
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0], "1200×630")

	msgs = check(declaredSizes, ogPage, 1200, 600)
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0], "declares height 630")

	noHeight := `<meta property="og:image" content="https://cdn.example.com/og.png"><meta property="og:image:width" content="1200">`
	msgs = check(declaredSizes, noHeight, 1200, 630)
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0], "page declares no height")
	assert.Empty(t, check(declaredSizes+"\n    optional: true", noHeight, 1200, 630))
}

func TestCheckImageNotAnImage(t *testing.T) {
	const imgURL = "https://cdn.example.com/og.png"
	tg := imageTargetOf(t, "width: 1200", ogPage)

	findings := tg.CheckSubresource(evidence(hop(imgURL, 200, htmlType)), []byte("<html>error</html>"))
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "not an image")

	assert.Empty(t, tg.CheckSubresource(evidence(hop(imgURL, 404, htmlType)), nil))

	findings = tg.CheckSubresource(evidence(hop(imgURL, 200, "Content-Type: image/png")), []byte("garbage"))
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "can not be read")
}

func TestCheckImageWebp(t *testing.T) {
	data, err := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	require.NoError(t, err)
	tg := imageTargetOf(t, "width: 1\n    height: 1", ogPage)
	assert.Empty(t, tg.CheckSubresource(evidence(hop("https://cdn.example.com/og.png", 200, "Content-Type: image/webp")), data))
}

func TestCollectSubresourcesCarriesDeclared(t *testing.T) {
	r := mustLoad(t, strings.Replace(imageRule, "%s", declaredSizes, 1))
	page := func(u string) PageRefs {
		pageURL := mustURL(t, u)
		return PageRefs{Page: u, Refs: r.CollectSubresources(parseDoc(t, ogPage), pageURL)}
	}
	refs := page("https://www.example.com/p/1").Refs
	require.Len(t, refs, 1)
	assert.Equal(t, map[string]string{"width": "1200", "height": "630"}, refs[0].Declared)

	other := PageRefs{Page: "https://www.example.com/a", Refs: r.CollectSubresources(parseDoc(t, `<meta property="og:image" content="https://cdn.example.com/og.png"><meta property="og:image:width" content="800">`), mustURL(t, "https://www.example.com/a"))}
	targets := r.SelectSubresources([]PageRefs{page("https://www.example.com/p/1"), other})
	require.Len(t, targets, 1)
	assert.Equal(t, "https://www.example.com/a", targets[0].Source)
	assert.Equal(t, map[string]string{"width": "800"}, targets[0].Declared)
}

func TestImageNeedsBodyAndContentType(t *testing.T) {
	r := mustLoad(t, strings.Replace(imageRule, "%s", "width: 1200", 1))
	tg := imageTargetOf(t, "width: 1200", ogPage)
	assert.True(t, tg.NeedsBody())
	assert.Equal(t, []string{"Content-Type"}, r.HeaderNames())
}

func TestLintImage(t *testing.T) {
	for name, tc := range map[string]struct{ rule, want string }{
		"no key":        {"{id: i, type: subresource, check: image, select: [img]}", "image check needs one of width, height, declared-width, declared-height"},
		"zero width":    {"{id: i, type: subresource, check: image, select: [img], width: 0}", "width must be positive"},
		"other check":   {"{id: i, type: subresource, check: status, expect: ['200'], select: [img], width: 5}", "only for image checks"},
		"declared mode": {"{id: i, type: subresource, check: image, select: [img], declared-width: {select: a}}", "exactly one of attr, text, jsonld"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte("rules:\n  - " + tc.rule + "\n"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

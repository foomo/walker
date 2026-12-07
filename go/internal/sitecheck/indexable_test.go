package sitecheck

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const indexableRules = `
rules:
  - id: canonical-target-indexable
    tags: [indexable]
    type: subresource
    select: ['link[rel=canonical]']
    attr: href
    check: indexable
`

func indexableTarget(t *testing.T, rules string) SubresourceTarget {
	t.Helper()
	r := mustLoad(t, rules)
	pageURL := mustURL(t, "https://www.example.com/de/damen?page=2")
	doc := page(t, `<html><head><link rel="canonical" href="/de/damen"></head></html>`)
	targets := r.SelectSubresources([]PageRefs{{Page: pageURL.String(), Refs: r.CollectSubresources(doc, pageURL)}})
	require.Len(t, targets, 1)
	return targets[0]
}

func TestCheckIndexable(t *testing.T) {
	const target = "https://www.example.com/de/damen"
	tg := indexableTarget(t, indexableRules)
	assert.True(t, tg.NeedsBody())

	for name, tc := range map[string]struct {
		headers []string
		body    string
		want    string
	}{
		"plain 200":                  {[]string{htmlType}, `<html><head></head></html>`, ""},
		"meta robots noindex":        {[]string{htmlType}, `<meta name="robots" content="index, noindex">`, "meta robots"},
		"meta robots none":           {[]string{htmlType}, `<meta name="ROBOTS" content="NONE">`, "meta robots"},
		"meta googlebot noindex":     {[]string{htmlType}, `<meta name="googlebot" content="noindex,nofollow">`, "meta googlebot"},
		"x-robots-tag noindex":       {[]string{htmlType, "X-Robots-Tag: noindex"}, `<p>ok</p>`, "X-Robots-Tag"},
		"x-robots-tag none":          {[]string{htmlType, "X-Robots-Tag: none"}, `<p>ok</p>`, "X-Robots-Tag"},
		"x-robots-tag for an agent":  {[]string{htmlType, "X-Robots-Tag: otherbot: noindex"}, `<p>ok</p>`, "X-Robots-Tag"},
		"x-robots-tag nofollow only": {[]string{htmlType, "X-Robots-Tag: nofollow, noarchive"}, `<p>ok</p>`, ""},
		"x-robots-tag on a pdf":      {[]string{"Content-Type: application/pdf", "X-Robots-Tag: noindex"}, ``, "X-Robots-Tag"},
		"meta nofollow only":         {[]string{htmlType}, `<meta name="robots" content="nofollow">`, ""},
		"meta of another name":       {[]string{htmlType}, `<meta name="description" content="noindex">`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			findings := tg.CheckSubresource(evidence(hop(target, 200, tc.headers...)), []byte(tc.body))
			if tc.want == "" {
				assert.Empty(t, findings)
				return
			}
			require.Len(t, findings, 1)
			assert.Contains(t, findings[0].Message, tc.want)
			assert.Equal(t, target, findings[0].URL)
			assert.Equal(t, "https://www.example.com/de/damen?page=2", findings[0].Source)
		})
	}

	t.Run("a redirect is judged on its last hop", func(t *testing.T) {
		ev := evidence(hop(target, 301, "X-Robots-Tag: noindex"), hop(target+"/", 200, htmlType))
		assert.Empty(t, tg.CheckSubresource(ev, []byte(`<p>ok</p>`)))
		ev = evidence(hop(target, 301), hop(target+"/", 200, htmlType, "X-Robots-Tag: noindex"))
		assert.Len(t, tg.CheckSubresource(ev, []byte(`<p>ok</p>`)), 1)
	})

	t.Run("an error response is the status check's business", func(t *testing.T) {
		assert.Empty(t, tg.CheckSubresource(evidence(hop(target, 404, htmlType, "X-Robots-Tag: noindex")), nil))
	})

	t.Run("agent limits the directives", func(t *testing.T) {
		agentTarget := indexableTarget(t, indexableRules+"    agent: Googlebot\n")
		ev := evidence(hop(target, 200, htmlType, "X-Robots-Tag: bingbot: noindex"))
		assert.Empty(t, agentTarget.CheckSubresource(ev, []byte(`<p>ok</p>`)))
		ev = evidence(hop(target, 200, htmlType, "X-Robots-Tag: googlebot: noindex"))
		assert.Len(t, agentTarget.CheckSubresource(ev, []byte(`<p>ok</p>`)), 1)
		ev = evidence(hop(target, 200, htmlType))
		assert.Len(t, agentTarget.CheckSubresource(ev, []byte(`<meta name="googlebot" content="noindex">`)), 1)
		assert.Empty(t, agentTarget.CheckSubresource(ev, []byte(`<meta name="bingbot" content="noindex">`)))
	})

	t.Run("the header is kept as evidence", func(t *testing.T) {
		assert.Contains(t, mustLoad(t, indexableRules).HeaderNames(), "X-Robots-Tag")
		assert.Contains(t, mustLoad(t, indexableRules).HeaderNames(), "Content-Type")
	})
}

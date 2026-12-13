package sitecheck

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const nestingRule = `{id: nav-nesting, type: nesting, select: ["nav li"]}`

func nestingFindings(t *testing.T, rule, nav string) ([]string, bool) {
	t.Helper()
	r := mustLoad(t, "rules:\n  - "+rule+"\n")
	pageURL, err := url.Parse("https://www.example.com/de")
	require.NoError(t, err)
	findings, ran := r.List[0].checkNesting(parseDoc(t, "<html><body><nav>"+nav+"</nav></body></html>"), pageURL)
	msgs := make([]string, 0, len(findings))
	for _, f := range findings {
		msgs = append(msgs, f.Message)
	}
	return msgs, ran
}

func TestNestingPasses(t *testing.T) {
	msgs, ran := nestingFindings(t, nestingRule, `<ul><li><a href="/de/women">w</a><ul><li><a href="/de/women/shoes">s</a></li></ul></li></ul>`)
	assert.Empty(t, msgs)
	assert.True(t, ran)
}

func TestNestingBreak(t *testing.T) {
	msgs, _ := nestingFindings(t, nestingRule, `<ul><li><a href="/de/women">w</a><ul><li><a href="/de/men/shoes">s</a></li></ul></li></ul>`)
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0], "https://www.example.com/de/men/shoes is not under its parent https://www.example.com/de/women")
}

func TestNestingSegmentBoundary(t *testing.T) {
	child := func(href string) string {
		return `<ul><li><a href="/de/women">w</a><ul><li><a href="` + href + `">c</a></li></ul></li></ul>`
	}
	msgs, _ := nestingFindings(t, nestingRule, child("/de/womenswear"))
	assert.Len(t, msgs, 1, "a path prefix that is not a segment prefix")
	msgs, _ = nestingFindings(t, nestingRule, child("/de/women"))
	assert.Len(t, msgs, 1, "equal to the parent")
	msgs, _ = nestingFindings(t, nestingRule, child("/de/women/"))
	assert.Len(t, msgs, 1, "equal to the parent with a trailing slash")
	msgs, _ = nestingFindings(t, nestingRule, child("/de/women/shoes/?x=1"))
	assert.Empty(t, msgs, "trailing slash and query do not matter")
}

func TestNestingOwnLink(t *testing.T) {
	msgs, ran := nestingFindings(t, nestingRule, `<ul><li><a href="/de/women">w</a><ul><li><a href="/de/women/shoes">s</a></li></ul></li></ul>`)
	assert.Empty(t, msgs)
	assert.True(t, ran)

	msgs, ran = nestingFindings(t, nestingRule, `<ul><li><span>group</span><ul><li><a href="/de/men">m</a><ul><li><a href="/de/women/shoes">s</a></li></ul></li></ul></li></ul>`)
	require.Len(t, msgs, 1, "the group has no own link; /de/men is the parent of /de/women/shoes")
	assert.Contains(t, msgs[0], "/de/women/shoes is not under its parent https://www.example.com/de/men")
	assert.True(t, ran)
}

func TestNestingSkipsUnusableLinks(t *testing.T) {
	for _, parent := range []string{`<a href="#">p</a>`, `<a href="javascript:void(0)">p</a>`, `<span>p</span>`} {
		msgs, ran := nestingFindings(t, nestingRule, `<ul><li>`+parent+`<ul><li><a href="/de/men">c</a></li></ul></li></ul>`)
		assert.Empty(t, msgs)
		assert.False(t, ran, parent)
	}
	msgs, ran := nestingFindings(t, nestingRule, `<ul><li><a href="/de/women">p</a><ul><li><a href="mailto:a@example.com">c</a></li></ul></li></ul>`)
	assert.Empty(t, msgs)
	assert.False(t, ran)
}

func TestNestingIgnore(t *testing.T) {
	nav := `<ul><li><a href="/de/women">w</a><ul><li><a href="/de/all">all</a></li></ul></li></ul>`
	msgs, _ := nestingFindings(t, nestingRule, nav)
	assert.Len(t, msgs, 1)
	msgs, _ = nestingFindings(t, `{id: nav-nesting, type: nesting, select: ["nav li"], ignore: ["https://www.example.com/de/all"]}`, nav)
	assert.Empty(t, msgs)
}

func TestNestingOtherHost(t *testing.T) {
	msgs, _ := nestingFindings(t, nestingRule, `<ul><li><a href="/de/women">w</a><ul><li><a href="https://other.example.com/de/women/shoes">s</a></li></ul></li></ul>`)
	assert.Len(t, msgs, 1)
}

func TestNestingCustomLink(t *testing.T) {
	nav := `<ul><li><a href="/de/other">x</a><a class="title" href="/de/women">w</a><ul><li><a class="title" href="/de/women/shoes">s</a></li></ul></li></ul>`
	msgs, ran := nestingFindings(t, `{id: nav-nesting, type: nesting, select: ["nav li"], link: "a.title"}`, nav)
	assert.Empty(t, msgs)
	assert.True(t, ran)
	msgs, _ = nestingFindings(t, nestingRule, nav)
	assert.Len(t, msgs, 1, "the default link of the outer item is /de/other")
}

func TestLintNesting(t *testing.T) {
	for name, tc := range map[string]struct{ rule, want string }{
		"no select":    {"{id: a, type: nesting}", "select is required"},
		"bad selector": {"{id: a, type: nesting, select: ['li[']}", "invalid selector"},
		"bad link":     {"{id: a, type: nesting, select: [li], link: 'a['}", "invalid selector"},
		"other mode":   {"{id: a, type: nesting, select: [li], expect: same}", "expect is path-descendant"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte("rules:\n  - " + tc.rule + "\n"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
	_, err := Load([]byte("rules:\n  - {id: a, type: nesting, select: [li], expect: path-descendant}\n"))
	require.NoError(t, err)
	_, err = Load([]byte("rules:\n  - {id: a, type: nesting, select: [li]}\n"))
	assert.NoError(t, err)
}

func TestNestingDefaultPortIsTheSameHost(t *testing.T) {
	msgs, _ := nestingFindings(t, nestingRule, `<ul><li><a href="/de/women">w</a><ul><li><a href="https://www.example.com:443/de/women/shoes">s</a></li></ul></li></ul>`)
	assert.Empty(t, msgs)
	msgs, _ = nestingFindings(t, nestingRule, `<ul><li><a href="/de/women">w</a><ul><li><a href="https://www.example.com:8443/de/women/shoes">s</a></li></ul></li></ul>`)
	assert.Len(t, msgs, 1, "another port is another host")
}

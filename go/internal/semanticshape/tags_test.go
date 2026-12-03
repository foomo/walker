package semanticshape

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const taggedShape = `
	<val:selector for="img:not([alt])" forbidden tags="Req-62.1"/>
	<h1 val:forbidden val:tags="Req-65.1, req-10"/>
	<nav val:forbidden/>
`

const taggedPage = `<img src="/a"><h1>x</h1><nav></nav>`

func loadTagged(t *testing.T) *Root {
	t.Helper()
	root, err := LoadRoot(writeRoot(t, map[string]string{"default.semanticshape.html": body(taggedShape)}))
	require.NoError(t, err)
	return root
}

func ruleTags(report *Report) map[string][]string {
	out := map[string][]string{}
	for _, f := range report.Findings {
		out[f.Path] = f.Tags
	}
	return out
}

func TestTagsOnFindings(t *testing.T) {
	root := loadTagged(t)
	report, err := root.Validate("test", []byte(body(taggedPage)))
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{
		"html/body/val:selector(img:not([alt]))": {"Req-62.1"},
		"html/body/h1":                           {"Req-65.1", "req-10"},
		"html/body/nav":                          nil,
	}, ruleTags(report))
	assert.NotNil(t, report.Score)
	assert.Equal(t, []string{"Req-62.1", "Req-65.1", "req-10"}, root.Tags())
}

func TestWithTagsInclude(t *testing.T) {
	root := loadTagged(t).WithTags([]string{"Req-62.1"}, nil)
	report, err := root.Validate("test", []byte(body(taggedPage)))
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"html/body/val:selector(img:not([alt]))": {"Req-62.1"}}, ruleTags(report))
	assert.Nil(t, report.Score, "a tag-filtered run has no score")
}

func TestWithTagsSkip(t *testing.T) {
	root := loadTagged(t).WithTags(nil, []string{"Req-62.1"})
	report, err := root.Validate("test", []byte(body(taggedPage)))
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"html/body/h1": {"Req-65.1", "req-10"}, "html/body/nav": nil}, ruleTags(report))
	assert.Nil(t, report.Score)
}

func TestWithTagsLeavesRootUntouched(t *testing.T) {
	root := loadTagged(t)
	_ = root.WithTags([]string{"Req-62.1"}, nil)
	report, err := root.Validate("test", []byte(body(taggedPage)))
	require.NoError(t, err)
	assert.Len(t, report.Findings, 3)
}

func TestWithTagsAncestorsProduceNoFindings(t *testing.T) {
	root, err := LoadRoot(writeRoot(t, map[string]string{"default.semanticshape.html": body(`
		<main><val:selector for="img" forbidden tags="deep"/></main>
	`)}))
	require.NoError(t, err)
	report, err := root.WithTags([]string{"deep"}, nil).Validate("test", []byte(body(`<main><img src="/a"></main><main></main>`)))
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"html/body/main[1]/val:selector(img)": {"deep"}}, ruleTags(report))
}

func TestWithTagsSkipDropsTheSubtree(t *testing.T) {
	root, err := LoadRoot(writeRoot(t, map[string]string{"default.semanticshape.html": body(`
		<main val:tags="skipme"><val:selector for="img" forbidden/></main>
	`)}))
	require.NoError(t, err)
	report, err := root.WithTags(nil, []string{"skipme"}).Validate("test", []byte(body(`<main><img src="/a"></main>`)))
	require.NoError(t, err)
	assert.Empty(t, report.Findings)
}

func TestTagsLint(t *testing.T) {
	_, err := LoadRoot(writeRoot(t, map[string]string{"default.semanticshape.html": body(`<h1 val:tags=""/>`)}))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "tags")
}

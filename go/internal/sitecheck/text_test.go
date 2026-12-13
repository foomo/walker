package sitecheck

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const titleSource = "sources: [{select: title, text: true, raw: true}]"

func textFindings(t *testing.T, rule, html string) ([]string, bool) {
	t.Helper()
	r := mustLoad(t, "rules:\n  - "+rule+"\n")
	findings, ran := r.List[0].checkText(parseDoc(t, html), mustURL(t, "https://www.example.com/de/"), nil)
	msgs := make([]string, 0, len(findings))
	for _, f := range findings {
		msgs = append(msgs, f.Message)
	}
	return msgs, ran
}

func titled(title string) string {
	return "<html><head><title>" + title + "</title></head><body></body></html>"
}

func TestTextOne(t *testing.T) {
	rule := "{id: t, type: text, " + titleSource + ", one: true}"
	msgs, ran := textFindings(t, rule, "<html><head><title>a</title><title>b</title></head></html>")
	assert.True(t, ran)
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0], "2 values, want 1")

	msgs, _ = textFindings(t, rule, "<html><head></head></html>")
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0], "no value found")

	msgs, ran = textFindings(t, "{id: t, type: text, "+titleSource+", one: true, optional: true}", "<html><head></head></html>")
	assert.Empty(t, msgs)
	assert.False(t, ran)
}

func TestTextNonEmpty(t *testing.T) {
	msgs, _ := textFindings(t, "{id: t, type: text, "+titleSource+", non-empty: true}", titled(" "))
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0], "empty")
}

func TestTextLengthCountsCharacters(t *testing.T) {
	rule := "{id: t, type: text, " + titleSource + ", max-length: 5}"
	msgs, _ := textFindings(t, rule, titled("für ✓"))
	assert.Empty(t, msgs)
	msgs, _ = textFindings(t, rule, titled("für ✓!"))
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0], "6 characters")

	msgs, _ = textFindings(t, "{id: t, type: text, "+titleSource+", min-length: 3}", titled("ab"))
	require.Len(t, msgs, 1)
}

func TestTextArtefacts(t *testing.T) {
	rule := "{id: t, type: text, " + titleSource + ", artefacts: true}"
	for _, title := range []string{
		"undefined | Shop", "Shoes null | Shop", "{{name}} | Shop", "Hi %s | Shop",
		"Shoes | | Shop", "| Shoes | Shop", "Shoes | Shop |", "Shoes  online | Shop", "NaN | Shop", "[object Object] | Shop",
	} {
		msgs, _ := textFindings(t, rule, titled(title))
		assert.NotEmpty(t, msgs, title)
	}
	for _, title := range []string{"Pullover für Damen online kaufen | Shop", "Banana | Shop", "Mercedes-Benz | Shop"} {
		msgs, _ := textFindings(t, rule, titled(title))
		assert.Empty(t, msgs, title)
	}
}

func TestTextSeparatorIsLiteral(t *testing.T) {
	rule := "{id: t, type: text, " + titleSource + ", artefacts: true, separators: ['|']}"
	msgs, _ := textFindings(t, rule, titled("a || b"))
	assert.NotEmpty(t, msgs)
	msgs, _ = textFindings(t, rule, titled("a . b"))
	assert.Empty(t, msgs)
}

func TestTextMatchEqualsStartsEndsWith(t *testing.T) {
	check := func(extra, title string) []string {
		msgs, _ := textFindings(t, "{id: t, type: text, "+titleSource+", "+extra+"}", titled(title))
		return msgs
	}
	assert.NotEmpty(t, check("ends-with: [' | Shop']", "Shoes"))
	assert.Empty(t, check("ends-with: [' | Shop']", "Shoes | Shop"))
	assert.NotEmpty(t, check("starts-with: ['Buy ']", "Shoes"))
	assert.Empty(t, check("starts-with: ['Buy ', 'Shop ']", "Shop Shoes"))
	assert.Empty(t, check("equals: [website]", "website"))
	assert.NotEmpty(t, check("equals: [website]", "product"))
	assert.Empty(t, check("match: '^https://'", "https://a.example.com/x.png"))
	assert.NotEmpty(t, check("match: '^https://'", "/x.png"))
	assert.NotEmpty(t, check("forbid: 'Shoes'", "Red Shoes"))
	assert.Empty(t, check("forbid: 'Shoes'", "Red Boots"))
}

func TestTextUSP(t *testing.T) {
	rule := "{id: t, type: text, " + titleSource + ", usp: {separator: '✓', within: 120}}"
	msgs, _ := textFindings(t, rule, titled("Discover shoes ✓ Wide selection ✓ Easy returns"))
	assert.Empty(t, msgs)

	late := strings.Repeat("a", 100) + " ✓ " + strings.Repeat("b", 27) + " ✓ more"
	msgs, _ = textFindings(t, rule, titled(late))
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0], "ends at 130")

	msgs, _ = textFindings(t, rule, titled("Discover shoes"))
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0], "no USP")
}

func TestLintText(t *testing.T) {
	for name, tc := range map[string]struct{ rule, want string }{
		"two sources":       {"{id: t, type: text, sources: [{select: a, attr: b}, {select: c, attr: d}], one: true}", "text takes exactly one source"},
		"artefacts not raw": {"{id: t, type: text, sources: [{select: title, text: true}], artefacts: true}", "raw: true"},
		"min above max":     {"{id: t, type: text, " + titleSource + ", min-length: 9, max-length: 3}", "min-length is above max-length"},
		"usp within":        {"{id: t, type: text, " + titleSource + ", usp: {separator: '✓'}}", "usp needs a separator and a positive within"},
		"bad match":         {"{id: t, type: text, " + titleSource + ", match: '('}", "regex"},
		"text key on equal": {"{id: t, type: equal, sources: [{select: a, attr: b}, {select: c, attr: d}], one: true}", "one is only for text rules"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte("rules:\n  - " + tc.rule + "\n"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestTextUSPMustNotBeEmpty(t *testing.T) {
	rule := "{id: t, type: text, " + titleSource + ", usp: {separator: '✓', within: 120}}"
	for _, text := range []string{"Shoes online ✓", "Shoes online ✓ ✓ more", "Shoes online ✓   "} {
		msgs, _ := textFindings(t, rule, titled(text))
		require.Len(t, msgs, 1, text)
		assert.Contains(t, msgs[0], "no USP", text)
	}
}

func TestText_Distinct(t *testing.T) {
	rule := `{id: once, type: text, distinct: true, normalize: [lower], sources: [{select: 'link[rel=alternate][hreflang]', attr: hreflang}]}`
	got, ran := textFindings(t, rule, altHTML("de-CH=/a", "fr-CH=/b", "x-default=/a"))
	assert.True(t, ran)
	assert.Empty(t, got)
	got, _ = textFindings(t, rule, altHTML("fr-CH=/b", "de-CH=/a", "fr-ch=/b"))
	assert.Equal(t, []string{`link[rel=alternate][hreflang] hreflang: "fr-ch" appears 2 times`}, got)

	_, err := Load([]byte("rules:\n  - {id: a, type: count, select: [a], min: 1, distinct: true}\n"))
	assert.ErrorContains(t, err, "distinct is only for text rules")
}

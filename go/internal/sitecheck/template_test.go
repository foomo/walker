package sitecheck

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const productTemplateRule = `
rules:
  - id: t
    type: template
    actual: {select: title, text: true}
    template: '{brand} {name}[ in {variant}] kaufen | Shop'
    slots:
      brand: {select: .brand, text: true}
      name: {select: .name, text: true}
      variant: {select: .variant, text: true, omit-if-in: name}
`

func productPage(title, name, variant string) string {
	page := fmt.Sprintf(`<html><head><title>%s</title></head><body><span class="brand">Nike</span>`, title)
	if name != "" {
		page += fmt.Sprintf(`<span class="name">%s</span>`, name)
	}
	if variant != "" {
		page += fmt.Sprintf(`<span class="variant">%s</span>`, variant)
	}
	return page + `</body></html>`
}

func templateFindings(t *testing.T, rules, html string) ([]string, bool) {
	t.Helper()
	r := mustLoad(t, rules)
	findings, ran := r.List[0].checkTemplate(parseDoc(t, html), mustURL(t, "https://www.example.com/de/"))
	msgs := make([]string, 0, len(findings))
	for _, f := range findings {
		msgs = append(msgs, f.Message)
	}
	return msgs, ran
}

func TestTemplateEqualsComposition(t *testing.T) {
	msgs, ran := templateFindings(t, productTemplateRule, productPage("Nike Air Max 90 in Weiss kaufen | Shop", "Air Max 90", "Weiss"))
	assert.True(t, ran)
	assert.Empty(t, msgs)

	msgs, _ = templateFindings(t, productTemplateRule, productPage("Nike Air Max 90 in Weiss | Shop", "Air Max 90", "Weiss"))
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0], "Nike Air Max 90 in Weiss kaufen | Shop")
	assert.Contains(t, msgs[0], "Nike Air Max 90 in Weiss | Shop")
}

func TestTemplateOptionalGroupDropsWithoutVariant(t *testing.T) {
	msgs, _ := templateFindings(t, productTemplateRule, productPage("Nike Air Max 90 kaufen | Shop", "Air Max 90", ""))
	assert.Empty(t, msgs)
}

func TestTemplateOmitsVariantContainedInName(t *testing.T) {
	msgs, _ := templateFindings(t, productTemplateRule, productPage("Nike Air Max 90 Schwarz kaufen | Shop", "Air Max 90 Schwarz", "schwarz"))
	assert.Empty(t, msgs)

	msgs, _ = templateFindings(t, productTemplateRule, productPage("Nike Air Max 90 Schwarz in Schwarz kaufen | Shop", "Air Max 90 Schwarz", "Schwarz"))
	assert.Len(t, msgs, 1)

	msgs, _ = templateFindings(t, productTemplateRule, productPage("Nike Müller Pulli kaufen | Shop", "Müller Pulli", "mueller"))
	assert.Empty(t, msgs)
}

func TestTemplateMissingSlotIsAFinding(t *testing.T) {
	msgs, ran := templateFindings(t, productTemplateRule, productPage("Nike kaufen | Shop", "", ""))
	assert.True(t, ran)
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0], "no value for slot name")

	optional := productTemplateRule + "    optional: true\n"
	msgs, ran = templateFindings(t, optional, "<html><head></head><body></body></html>")
	assert.Empty(t, msgs)
	assert.False(t, ran)
}

func TestTemplateEscapes(t *testing.T) {
	rule := `
rules:
  - id: t
    type: template
    actual: {select: title, text: true}
    template: '\[{h1}\] \{x\} \\'
    slots:
      h1: {select: h1, text: true}
`
	msgs, _ := templateFindings(t, rule, `<html><head><title>[x] {x} \</title></head><body><h1>x</h1></body></html>`)
	assert.Empty(t, msgs)
}

func TestTemplateLengthWithoutShorten(t *testing.T) {
	rule := `
rules:
  - id: t
    type: template
    actual: {select: title, text: true}
    template: '{h1} | Shop'
    max-length: 12
    slots:
      h1: {select: h1, text: true}
`
	msgs, _ := templateFindings(t, rule, `<html><head><title>Shoes | Shop</title></head><body><h1>Shoes</h1></body></html>`)
	assert.Empty(t, msgs)
	msgs, _ = templateFindings(t, rule, `<html><head><title>Sneakers | Shop</title></head><body><h1>Sneakers</h1></body></html>`)
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0], "15 characters, at most 12")
}

func TestLintTemplate(t *testing.T) {
	const slots = "slots: {h1: {select: h1, text: true}}"
	for name, tc := range map[string]struct{ rule, want string }{
		"no template":    {"{id: t, type: template, actual: {select: title, text: true}, " + slots + "}", "template is required"},
		"no actual":      {"{id: t, type: template, template: '{h1}', " + slots + "}", "actual is required"},
		"unknown slot":   {"{id: t, type: template, actual: {select: title, text: true}, template: '{nope}', " + slots + "}", `unknown slot "nope"`},
		"unterminated":   {"{id: t, type: template, actual: {select: title, text: true}, template: '[{h1}', " + slots + "}", "unterminated group"},
		"nested":         {"{id: t, type: template, actual: {select: title, text: true}, template: '[[{h1}]]', " + slots + "}", "groups do not nest"},
		"stray bracket":  {"{id: t, type: template, actual: {select: title, text: true}, template: '{h1}]', " + slots + "}", "unexpected ]"},
		"unknown escape": {"{id: t, type: template, actual: {select: title, text: true}, template: '\\n{h1}', " + slots + "}", "unknown escape"},
		"omit unknown":   {"{id: t, type: template, actual: {select: title, text: true}, template: '{h1}', slots: {h1: {select: h1, text: true, omit-if-in: nope}}}", `omit-if-in names the unknown slot "nope"`},
		"slot no mode":   {"{id: t, type: template, actual: {select: title, text: true}, template: '{h1}', slots: {h1: {select: h1}}}", "exactly one of attr, text, jsonld"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte("rules:\n  - " + tc.rule + "\n"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

const wordsRule = `
rules:
  - id: t
    type: template
    actual: {select: title, text: true}
    template: 'Shop {h1} Online | Shop'
    max-length: 36
    shorten: words
    shorten-slots: [h1]
    slots:
      h1: {select: h1, text: true}
`

func headingPage(title, h1 string) string {
	return fmt.Sprintf(`<html><head><title>%s</title></head><body><h1>%s</h1></body></html>`, title, h1)
}

func TestTemplateShortenWords(t *testing.T) {
	const h1 = "Winter Sneakers for Women in Black"
	ok := func(title string) bool {
		msgs, _ := templateFindings(t, wordsRule, headingPage(title, h1))
		return len(msgs) == 0
	}
	assert.True(t, ok("Shop Winter Sneakers Online | Shop"))
	assert.False(t, ok("Shop Winter Online | Shop"), "not tight: Sneakers would still fit")
	assert.False(t, ok("Shop Winter Sneakers for Online | Shop"), "too long")
	assert.False(t, ok("Shop Winter Sneak Online | Shop"), "cut mid-word")
	assert.False(t, ok("Shop Winter Sneakers Online"), "suffix dropped")
	assert.False(t, ok("Shop "+h1+" Online | Shop"), "not shortened")
}

func TestTemplateShortenWordsOnlyWhenNeeded(t *testing.T) {
	msgs, _ := templateFindings(t, wordsRule, headingPage("Shop Sho Online | Shop", "Shoes"))
	assert.NotEmpty(t, msgs)
	msgs, _ = templateFindings(t, wordsRule, headingPage("Shop Shoes Online | Shop", "Shoes"))
	assert.Empty(t, msgs)
}

func TestTemplateShortenWordsCountsCharacters(t *testing.T) {
	rule := `
rules:
  - id: t
    type: template
    actual: {select: title, text: true}
    template: '{h1} ✓'
    max-length: 9
    shorten: words
    slots:
      h1: {select: h1, text: true}
`
	msgs, _ := templateFindings(t, rule, headingPage("Schühe ✓", "Schühe für Damen"))
	assert.Empty(t, msgs)
}

const segmentsRule = `
rules:
  - id: t
    type: template
    actual: {select: title, text: true}
    template: 'Discover {h1} at Example ✓ Wide selection ✓ Top brands ✓ Order easily.'
    max-length: %d
    shorten: segments
    separator: ' ✓ '
    %s
    slots:
      h1: {select: h1, text: true}
`

func TestTemplateShortenSegments(t *testing.T) {
	rule := fmt.Sprintf(segmentsRule, 60, "")
	ok := func(title string) bool {
		msgs, _ := templateFindings(t, rule, headingPage(title, "Winter Sneakers"))
		return len(msgs) == 0
	}
	assert.True(t, ok("Discover Winter Sneakers at Example ✓ Wide selection"))
	assert.True(t, ok("Discover Winter Sneakers at Example ✓ Wide selection."))
	assert.False(t, ok("Discover Winter Sneakers at Example ✓ Wide selection ✓ Top brands"), "too long")
	assert.False(t, ok("Discover Winter Sneakers at Example"), "dropped more than needed")
	assert.False(t, ok("Discover Winter Sneakers at Example ✓ Wide sel"), "cut inside a segment")

	msgs, _ := templateFindings(t, fmt.Sprintf(segmentsRule, 40, "keep-segments: 2"), headingPage("x", "Winter Sneakers"))
	require.Len(t, msgs, 1)
	assert.Contains(t, msgs[0], "can not fit")
}

func TestLintTemplateShorten(t *testing.T) {
	const base = "type: template, actual: {select: title, text: true}, template: '{h1}', slots: {h1: {select: h1, text: true}}"
	for name, tc := range map[string]struct{ rule, want string }{
		"shorten without max":   {"{id: t, " + base + ", shorten: words}", "shorten needs max-length"},
		"segments no separator": {"{id: t, " + base + ", max-length: 5, shorten: segments}", "segments needs a separator"},
		"unknown mode":          {"{id: t, " + base + ", max-length: 5, shorten: letters}", "shorten is words or segments"},
		"unknown shorten slot":  {"{id: t, " + base + ", max-length: 5, shorten: words, shorten-slots: [nope]}", `shorten-slots names the unknown slot "nope"`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte("rules:\n  - " + tc.rule + "\n"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestTemplateShortenSegmentsSeparatorWithoutSpaces(t *testing.T) {
	rule := `
rules:
  - id: t
    type: template
    actual: {select: title, text: true}
    template: 'Discover {h1} ✓ Wide selection ✓ Top brands'
    max-length: 31
    shorten: segments
    separator: '✓'
    slots:
      h1: {select: h1, text: true}
`
	msgs, _ := templateFindings(t, rule, headingPage("Discover Shoes ✓ Wide selection", "Shoes"))
	assert.Empty(t, msgs)
	msgs, _ = templateFindings(t, rule, headingPage("Discover Shoes", "Shoes"))
	assert.NotEmpty(t, msgs)
}

func TestTemplateRuleNormalizeAppliesToSlotsAndFrame(t *testing.T) {
	rule := `
rules:
  - id: t
    type: template
    actual: {select: title, text: true}
    template: '{h1} | Shop'
    normalize: [lower]
    slots:
      h1: {select: h1, text: true}
`
	msgs, _ := templateFindings(t, rule, headingPage("shoes | shop", "Shoes"))
	assert.Empty(t, msgs)
	msgs, _ = templateFindings(t, rule, headingPage("boots | shop", "Shoes"))
	assert.NotEmpty(t, msgs)
}

func TestLintTemplateKeysOnOtherRuleTypes(t *testing.T) {
	const src = "sources: [{select: title, text: true, raw: true}]"
	for name, tc := range map[string]struct{ rule, want string }{
		"separator on text":     {"{id: t, type: text, " + src + ", separator: '|'}", "separator is only for template rules"},
		"template on equal":     {"{id: t, type: equal, sources: [{select: a, attr: b}, {select: c, attr: d}], template: '{x}'}", "template is only for template rules"},
		"sources on template":   {"{id: t, type: template, actual: {select: title, text: true}, template: 'x', " + src + "}", "template takes actual and slots, not sources"},
		"zero max-length":       {"{id: t, type: text, " + src + ", max-length: 0}", "max-length must be positive"},
		"negative min-length":   {"{id: t, type: text, " + src + ", min-length: -5}", "min-length must not be negative"},
		"keep-segments on text": {"{id: t, type: text, " + src + ", keep-segments: 2}", "keep-segments is only for template rules"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte("rules:\n  - " + tc.rule + "\n"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

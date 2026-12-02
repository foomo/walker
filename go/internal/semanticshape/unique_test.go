package semanticshape

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func uniqueFindings(t *testing.T, rule, alts string) []*Finding {
	t.Helper()
	var imgs strings.Builder
	for _, alt := range strings.Split(alts, ",") {
		imgs.WriteString(`<img src="/i" alt="` + alt + `">`)
	}
	report := validateInline(t, map[string]string{"default.semanticshape.html": body(`<val:selector for="main img" attr-alt="` + rule + `"/>`)},
		pageBody("<main>"+imgs.String()+"</main>"))
	return report.Findings
}

func TestUniqueAttribute(t *testing.T) {
	same := uniqueFindings(t, "unique", "red,red,red,red")
	require.Len(t, same, 3, "n identical values give n-1 findings")
	assert.Equal(t, "attr:unique", same[0].Rule)
	assert.Contains(t, same[0].Message, `"red"`)
	assert.Equal(t, "html/body/val:selector(main img)[2]@alt", same[0].Path)
	assert.Equal(t, SeverityError, same[0].Severity)

	assert.Empty(t, uniqueFindings(t, "unique", "red,green,blue"))
}

func TestUniqueAttributeEmptyValuesCountToo(t *testing.T) {
	findings := uniqueFindings(t, "unique", ",,x")
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, `""`)
}

func TestUniqueMaxDuplicates(t *testing.T) {
	assert.Empty(t, uniqueFindings(t, "unique:max-duplicates=1", "a,a,b,c"), "one duplicate is allowed")
	three := uniqueFindings(t, "unique:max-duplicates=1", "a,a,a,b")
	require.Len(t, three, 1)
	assert.Equal(t, "html/body/val:selector(main img)[3]@alt", three[0].Path)
	assert.Len(t, uniqueFindings(t, "unique:max-duplicates=0", "a,a"), 1)
}

func TestUniqueIsCountedPerValue(t *testing.T) {
	findings := uniqueFindings(t, "unique", "a,b,a,b,c")
	assert.Len(t, findings, 2)
}

func TestUniqueWithOtherRulesAndSeverity(t *testing.T) {
	findings := uniqueFindings(t, "required; unique; severity:warn", "a,a")
	require.Len(t, findings, 1)
	assert.Equal(t, SeverityWarn, findings[0].Severity)
}

func TestUniqueLint(t *testing.T) {
	for name, rule := range map[string]string{
		"unknown option":  "unique:foo=1",
		"not a number":    "unique:max-duplicates=x",
		"negative number": "unique:max-duplicates=-1",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := LoadRoot(writeRoot(t, map[string]string{"default.semanticshape.html": body(`<img val:attr-alt="` + rule + `"/>`)}))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "unique")
		})
	}
}

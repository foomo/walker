package sitecheck

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckConsole(t *testing.T) {
	rule := targetOf(t, "console", "    forbid: 'preloaded using link preload but not used|Failed to load resource'\n")
	unused := ConsoleMessage{
		Text:   `The resource https://x/hero.jpg was preloaded using link preload but not used within a few seconds from the window's load event. Please make sure it has an appropriate ` + "`as`" + ` value and it is preloaded intentionally.`,
		Source: "https://x/",
		Line:   0,
	}
	other := ConsoleMessage{Text: "hello", Source: "https://x/app.js", Line: 3}
	failed := ConsoleMessage{Text: "Failed to load resource: the server responded with a status of 404 ()", Source: "https://x/missing.js", Line: 1}

	got := rule.CheckConsole([]ConsoleMessage{other, unused, unused, failed})
	assert.Equal(t, []string{
		"console: " + unused.Text + " (https://x/)",
		"console: Failed to load resource: the server responded with a status of 404 () (https://x/missing.js:1)",
	}, messages(got), "a message is reported once, whatever else the page logs is left alone")
	assert.Empty(t, rule.CheckConsole([]ConsoleMessage{other}))
	assert.Empty(t, rule.CheckConsole(nil))
}

func TestConsoleLint(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{"forbid", "    type: console\n    sample: 1\n    forbid: 'not used'\n", ""},
		{"forbid is required", "    type: console\n    sample: 1\n", "forbid"},
		{"bad regex", "    type: console\n    sample: 1\n    forbid: '('\n", "regex"},
		{"unbounded", "    type: console\n    forbid: x\n", "sample or when.url"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := loadOneRule(c.body)
			if c.want == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), c.want)
		})
	}
}

func TestNeedsRendererCountsConsoleRules(t *testing.T) {
	r, err := loadOneRule("    type: console\n    sample: 1\n    forbid: x\n")
	require.NoError(t, err)
	assert.True(t, r.NeedsRenderer())
}

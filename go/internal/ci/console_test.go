package ci

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeConsole struct {
	fakeRenderer
	messages map[string][]sitecheck.ConsoleMessage
	failing  bool
}

func (f *fakeConsole) Console(_ context.Context, target string, _ http.Header) ([]sitecheck.ConsoleMessage, error) {
	if f.failing {
		return nil, errors.New("chrome crashed")
	}
	for suffix, m := range f.messages {
		if len(target) >= len(suffix) && target[len(target)-len(suffix):] == suffix {
			return m, nil
		}
	}
	return nil, nil
}

const consoleRules = `
rules:
  - id: no-unused-preload
    type: console
    sample: 0
    when: {url: '/p/'}
    forbid: 'preloaded using link preload but not used'
`

func TestConsoleRuleOverHTTP(t *testing.T) {
	srv := serve(t, serveHTML(map[string]func(*http.Request) string{
		"/p/ok":  static(`<html></html>`),
		"/p/bad": static(`<html></html>`),
		"/other": static(`<html></html>`),
	}))
	browser := &fakeConsole{messages: map[string][]sitecheck.ConsoleMessage{
		"/p/bad": {{Text: "The resource https://x/h.jpg was preloaded using link preload but not used within a few seconds", Source: "https://x/p/bad"}, {Text: "hello", Source: "a.js", Line: 1}},
		"/other": {{Text: "preloaded using link preload but not used"}},
	}}
	rules := loadChecks(t, consoleRules)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/p/ok", srv.URL + "/p/bad", srv.URL + "/other"}, ValidateOptions{Checks: rules, Renderer: browser, Agent: "walker-test"})
	assert.Empty(t, messagesOf(results[0], "no-unused-preload"))
	assert.Contains(t, results[0].Ran, "no-unused-preload")
	require.Len(t, messagesOf(results[1], "no-unused-preload"), 1)
	assert.Contains(t, messagesOf(results[1], "no-unused-preload")[0], "preloaded using link preload but not used")
	assert.NotContains(t, results[2].Ran, "no-unused-preload", "the rule only selects /p/ pages")
}

func TestConsoleRuleNeedsABrowserThatLogs(t *testing.T) {
	srv := serve(t, serveHTML(map[string]func(*http.Request) string{"/p/a": static(`<html></html>`), "/p/b": static(`<html></html>`)}))
	rules := loadChecks(t, consoleRules)
	for name, renderer := range map[string]Renderer{"none": nil, "a renderer that does not log": &fakeRenderer{}} {
		results := ValidatePages(t.Context(), nil, []string{srv.URL + "/p/a", srv.URL + "/p/b"}, ValidateOptions{Checks: rules, Renderer: renderer})
		got := messagesOf(results[0], "no-unused-preload")
		require.Len(t, got, 1, name)
		assert.Contains(t, got[0], "cannot run", name)
		assert.Contains(t, got[0], "--chrome", name)
		assert.Empty(t, messagesOf(results[1], "no-unused-preload"), "reported once per rule")
	}
}

func TestConsoleBrowserFailure(t *testing.T) {
	srv := serve(t, serveHTML(map[string]func(*http.Request) string{"/p/a": static(`<html></html>`)}))
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/p/a"}, ValidateOptions{Checks: loadChecks(t, consoleRules), Renderer: &fakeConsole{failing: true}})
	assert.Equal(t, []string{"console: request failed: chrome crashed"}, messagesOf(results[0], "no-unused-preload"))
}

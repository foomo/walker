package ci

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func serveHTML(pages map[string]func(r *http.Request) string) http.Handler {
	mux := http.NewServeMux()
	for path, body := range pages {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, body(r))
		})
	}
	return mux
}

func static(s string) func(*http.Request) string { return func(*http.Request) string { return s } }

func messagesOf(r PageResult, rule string) []string {
	var out []string
	for _, f := range r.Checks {
		if f.Rule == rule {
			out = append(out, f.Message)
		}
	}
	return out
}

func TestParityAcrossUserAgents(t *testing.T) {
	srv := serve(t, serveHTML(map[string]func(*http.Request) string{
		"/p/1": func(r *http.Request) string {
			ua := r.UserAgent()
			switch {
			case strings.Contains(ua, "GPTBot"):
				return `<html><body><h1>Shoe</h1><script nonce="x2">1</script></body></html>`
			case strings.Contains(ua, "Googlebot"):
				return `<html><body><h1>Shoe</h1><script nonce="x3">1</script></body></html>`
			}
			return `<html><body><h1>Shoe</h1><script nonce="x1">1</script></body></html>`
		},
		"/p/2": func(r *http.Request) string {
			if strings.Contains(r.UserAgent(), "GPTBot") {
				return `<html><body><h1>Please enable JavaScript</h1></body></html>`
			}
			return `<html><body><h1>Boot</h1></body></html>`
		},
	}))
	rules := loadChecks(t, `
rules:
  - id: crawler-parity
    type: parity
    strip: ['nonce="[^"]*"']
    variants:
      - {name: googlebot, agent: "Googlebot/2.1"}
      - {name: gptbot, agent: "GPTBot/1.0"}
`)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/p/1", srv.URL + "/p/2"}, ValidateOptions{Checks: rules})
	require.Len(t, results, 2)
	assert.Empty(t, messagesOf(results[0], "crawler-parity"), "nonces are stripped")
	assert.Contains(t, results[0].Ran, "crawler-parity")
	got := messagesOf(results[1], "crawler-parity")
	require.Len(t, got, 1)
	assert.Contains(t, got[0], "variant gptbot: content differs from the default request")
	assert.Contains(t, got[0], "Please enable JavaScript")
}

func TestParityIdenticalResponses(t *testing.T) {
	srv := serve(t, serveHTML(map[string]func(*http.Request) string{"/p": static("<html></html>")}))
	rules := loadChecks(t, "rules:\n  - {id: parity, type: parity, variants: [{name: bot, agent: B}]}\n")
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/p"}, ValidateOptions{Checks: rules})
	assert.Empty(t, messagesOf(results[0], "parity"))
}

func TestLinkedFromParent(t *testing.T) {
	srv := serve(t, serveHTML(map[string]func(*http.Request) string{
		"/c/shoes":        static(`<html><body><a href="/c/shoes/f/red">red</a><noscript><a href="/c/shoes/f/blue">blue</a></noscript></body></html>`),
		"/c/shoes/f/red":  static(`<html></html>`),
		"/c/shoes/f/blue": static(`<html></html>`),
	}))
	rules := loadChecks(t, `
rules:
  - id: facet-linked
    type: linked-from
    match: '^(.*/c/[^/]+)/f/[^/]+$'
    from: '${1}'
`)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/c/shoes", srv.URL + "/c/shoes/f/red", srv.URL + "/c/shoes/f/blue"}, ValidateOptions{Checks: rules})
	assert.Empty(t, messagesOf(results[0], "facet-linked"))
	assert.Empty(t, messagesOf(results[1], "facet-linked"))
	assert.Contains(t, results[1].Ran, "facet-linked")
	assert.Equal(t, []string{"not linked from " + srv.URL + "/c/shoes"}, messagesOf(results[2], "facet-linked"))
}

type fakeRenderer struct {
	mu     sync.Mutex
	calls  []string
	agents []string
	html   map[string]string
	err    error
}

func (f *fakeRenderer) Render(_ context.Context, target string, header http.Header) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, target)
	f.agents = append(f.agents, header.Get("User-Agent"))
	if f.err != nil {
		return nil, f.err
	}
	for suffix, h := range f.html {
		if strings.HasSuffix(target, suffix) {
			return []byte(h), nil
		}
	}
	return nil, errors.New("no page")
}

const renderedRules = `
rules:
  - id: hydration
    type: rendered
    sources:
      - {select: 'h1', text: true}
      - {select: 'a.tile', attr: href}
`

func TestRenderedComparesRawAndRendered(t *testing.T) {
	srv := serve(t, serveHTML(map[string]func(*http.Request) string{
		"/c/ok":  static(`<html><body><h1>Shoes</h1><a class="tile" href="/p/1">1</a></body></html>`),
		"/c/csr": static(`<html><body><h1>Shoes</h1><a class="tile" href="/p/1">1</a></body></html>`),
	}))
	renderer := &fakeRenderer{html: map[string]string{
		"/c/ok":  `<html><body><h1>Shoes</h1><a class="tile" href="/p/1">1</a></body></html>`,
		"/c/csr": `<html><body><h1>Shoes</h1><a class="tile" href="/p/1">1</a><a class="tile" href="/p/2">2</a></body></html>`,
	}}
	rules := loadChecks(t, renderedRules)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/c/ok", srv.URL + "/c/csr"}, ValidateOptions{Checks: rules, Renderer: renderer, Agent: "walker-test"})
	assert.Empty(t, messagesOf(results[0], "hydration"))
	assert.Contains(t, results[0].Ran, "hydration")
	assert.Equal(t, []string{`a.tile href: only exists after rendering: "/p/2"`}, messagesOf(results[1], "hydration"))
	assert.Len(t, renderer.calls, 2, "each page is rendered once")
	assert.Equal(t, []string{"walker-test", "walker-test"}, renderer.agents)
}

func TestRenderedWithoutBrowserFailsInsteadOfPassing(t *testing.T) {
	srv := serve(t, serveHTML(map[string]func(*http.Request) string{
		"/a": static(`<html><h1>A</h1></html>`), "/b": static(`<html><h1>B</h1></html>`),
	}))
	rules := loadChecks(t, renderedRules)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/a", srv.URL + "/b"}, ValidateOptions{Checks: rules})
	got := messagesOf(results[0], "hydration")
	require.Len(t, got, 1)
	assert.Contains(t, got[0], "cannot run")
	assert.Contains(t, got[0], "--chrome")
	assert.Empty(t, messagesOf(results[1], "hydration"), "reported once per rule")
}

func TestRenderedBrowserFailure(t *testing.T) {
	srv := serve(t, serveHTML(map[string]func(*http.Request) string{"/a": static(`<html><h1>A</h1></html>`)}))
	rules := loadChecks(t, renderedRules)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/a"}, ValidateOptions{Checks: rules, Renderer: &fakeRenderer{err: errors.New("chrome crashed")}})
	assert.Equal(t, []string{"rendered page: request failed: chrome crashed"}, messagesOf(results[0], "hydration"))
}

func TestDocumentRulesRunOnPages(t *testing.T) {
	srv := serve(t, serveHTML(map[string]func(*http.Request) string{
		"/p/1": static(`<html><head><script type="application/ld+json">{"@type":"Product","name":"S","offers":{"price":"19,90"}}</script></head><body><b class="price">CHF 20.00</b><noscript><a href="/x">x</a></noscript></body></html>`),
	}))
	rules := loadChecks(t, `
rules:
  - id: price-matches
    type: equal
    sources:
      - {jsonld: [price], in-type: [Product], normalize: [number]}
      - {select: .price, text: true, normalize: [number]}
  - id: no-noscript-only
    type: noscript
    sources: [{select: 'a[href]', attr: href}]
`)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/p/1"}, ValidateOptions{Checks: rules})
	assert.Equal(t, []string{`jsonld price of Product is "19.9" but .price text is "20"`}, messagesOf(results[0], "price-matches"))
	assert.Equal(t, []string{`a[href] href "/x" exists only inside <noscript>`}, messagesOf(results[0], "no-noscript-only"))
}

func TestCrawlRunsTheContentAndLinkRules(t *testing.T) {
	srv := serve(t, serveHTML(map[string]func(*http.Request) string{
		"/":               static(`<html><body><a href="/c/shoes">s</a></body></html>`),
		"/c/shoes":        static(`<html><body><h1>Shoes</h1><a href="/c/shoes/f/red">r</a><noscript><a href="/c/shoes/f/blue">b</a></noscript></body></html>`),
		"/c/shoes/f/red":  static(`<html><body><h1>Red</h1></body></html>`),
		"/c/shoes/f/blue": static(`<html><body><h1>Blue</h1></body></html>`),
	}))
	conf := demoConf(srv.URL)
	conf.ShapeRoot = ""
	checks := loadChecks(t, `
rules:
  - id: facet-linked
    type: linked-from
    match: '^(.*/c/[^/]+)/f/[^/]+$'
    from: '${1}'
  - id: one-h1
    type: count
    select: [h1]
    max: 1
`)
	results, _, err := Crawl(context.Background(), conf, CrawlOptions{Checks: checks})
	require.NoError(t, err)
	got := byURL(results)
	assert.Empty(t, messagesOf(got[srv.URL+"/c/shoes/f/red"], "facet-linked"))
	assert.Equal(t, []string{"not linked from " + srv.URL + "/c/shoes"}, messagesOf(got[srv.URL+"/c/shoes/f/blue"], "facet-linked"),
		"the crawler follows noscript links, the rule does not count them")
	assert.Contains(t, got[srv.URL+"/c/shoes"].Ran, "one-h1")
}

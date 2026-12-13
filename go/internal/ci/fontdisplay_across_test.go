package ci

import (
	"net/http"
	"testing"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFontDisplayCheckOverHTTP(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><link rel="stylesheet" href="/built.css"></head><body></body></html>`))
	})
	mux.HandleFunc("/built.css", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write([]byte(`@font-face{font-family:Inter;src:url(/i.woff2)}@font-face{font-family:Mono;font-display:swap;src:url(/m.woff2)}`))
	})
	srv := serve(t, mux)
	rules, err := sitecheck.Load([]byte(`
rules:
  - id: font-display
    type: subresource
    check: font-display
    select: ['link[rel=stylesheet]']
    attr: href
`))
	require.NoError(t, err)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/"}, ValidateOptions{Checks: rules})
	require.Len(t, results, 1)
	require.Len(t, results[0].Checks, 1)
	assert.Equal(t, `@font-face "Inter" has no font-display, want swap, optional or fallback`, results[0].Checks[0].Message)
	assert.Equal(t, srv.URL+"/built.css", results[0].Checks[0].URL)
}

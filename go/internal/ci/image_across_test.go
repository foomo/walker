package ci

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"testing"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const ogImageChecks = `
rules:
  - id: og-image-size
    type: subresource
    check: image
    select: ['meta[property="og:image"]']
    attr: content
    width: 1200
    declared-height: {select: 'meta[property="og:image:height"]', attr: content}
`

func ogShop(t *testing.T) *http.ServeMux {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1200, 630))))
	mux := http.NewServeMux()
	page := func(path, img, height string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<html><head><meta property="og:image" content="%s"><meta property="og:image:height" content="%s"></head><body></body></html>`, img, height)
		})
	}
	page("/ok", "/og.png", "630")
	page("/wrong", "/og-other.png", "600")
	page("/error-page", "/broken.png", "630")
	for _, path := range []string{"/og.png", "/og-other.png"} {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(buf.Bytes())
		})
	}
	mux.HandleFunc("/broken.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body>oops</body></html>"))
	})
	return mux
}

func TestImageCheckOverHTTP(t *testing.T) {
	srv := serve(t, ogShop(t))
	rules, err := sitecheck.Load([]byte(ogImageChecks))
	require.NoError(t, err)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/ok", srv.URL + "/wrong", srv.URL + "/error-page"}, ValidateOptions{Checks: rules})
	require.Len(t, results, 3)

	assert.Empty(t, results[0].Checks)
	assert.Equal(t, []string{"og-image-size"}, results[0].Ran)

	require.Len(t, results[1].Checks, 1)
	assert.Contains(t, results[1].Checks[0].Message, "the page declares height 600")
	assert.Equal(t, srv.URL+"/wrong", results[1].Checks[0].Source)
	assert.Equal(t, srv.URL+"/og-other.png", results[1].Checks[0].URL)

	require.Len(t, results[2].Checks, 1)
	assert.Contains(t, results[2].Checks[0].Message, "not an image")
}

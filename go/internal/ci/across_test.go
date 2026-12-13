package ci

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const imageChecks = `
decisions:
  image-negotiation: %t
rules:
  - id: image-format-avif
    tags: [req-10, Req-65.1]
    type: subresource
    select: ["img[src]", "img[srcset]", "source[srcset]"]
    sample: 20
    request: {headers: {Accept: "image/avif,image/webp,image/apng,image/svg+xml,image/*,*/*;q=0.8"}}
    check: header
    name: Content-Type
    value: {regex: '^image/avif(;|$)'}
  - id: image-format-webp
    tags: [req-10, Req-65.1]
    type: subresource
    select: ["img[src]", "img[srcset]", "source[srcset]"]
    sample: 20
    request: {headers: {Accept: "image/webp,image/apng,image/svg+xml,image/*,*/*;q=0.8"}}
    check: header
    name: Content-Type
    value: {regex: '^image/webp(;|$)'}
  - id: image-format-legacy
    tags: [req-10, Req-65.1]
    type: subresource
    select: ["img[src]", "img[srcset]", "source[srcset]"]
    sample: 20
    request: {headers: {Accept: "image/jpeg,image/png,image/*;q=0.8,*/*;q=0.5"}}
    check: header
    name: Content-Type
    value: {regex: '^image/jpeg(;|$)'}
  - id: image-vary-accept
    tags: [req-10, Req-65.1]
    type: subresource
    select: ["img[src]", "img[srcset]", "source[srcset]"]
    sample: 20
    request: {headers: {Accept: "image/avif,image/webp,*/*"}}
    check: header
    name: Vary
    value: {regex: '(?i)(^|,\s*)(accept|\*)\s*(,|$)'}
    enabled-if: image-negotiation
  - id: image-status
    tags: [req-10, Req-64.7]
    type: subresource
    select: ["img[src]"]
    sample: 20
    check: status
    expect: ["200"]
`

type imageShop struct {
	*http.ServeMux
	negotiate bool
	mu        sync.Mutex
	hits      map[string]int
}

// newImageShop serves pages that reference images; the image endpoint answers
// image/jpeg to everybody, or by Accept with a Vary header when negotiate is set
func newImageShop(negotiate bool, pages map[string]string) *imageShop {
	shop := &imageShop{ServeMux: http.NewServeMux(), negotiate: negotiate, hits: map[string]int{}}
	for path, body := range pages {
		shop.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html><body>" + body + "</body></html>"))
		})
	}
	shop.HandleFunc("/image/", func(w http.ResponseWriter, r *http.Request) {
		accept := r.Header.Get("Accept")
		shop.mu.Lock()
		shop.hits[r.URL.Path+" "+accept]++
		shop.mu.Unlock()
		contentType := "image/jpeg"
		if negotiate {
			w.Header().Set("Vary", "Accept")
			switch {
			case strings.Contains(accept, "image/avif"):
				contentType = "image/avif"
			case strings.Contains(accept, "image/webp"):
				contentType = "image/webp"
			}
		}
		w.Header().Set("Content-Type", contentType)
	})
	return shop
}

func imageResults(t *testing.T, shop *imageShop, decision bool, paths ...string) []PageResult {
	t.Helper()
	srv := serve(t, shop)
	rules, err := sitecheck.Load([]byte(fmt.Sprintf(imageChecks, decision)))
	require.NoError(t, err)
	targets := make([]string, 0, len(paths))
	for _, p := range paths {
		targets = append(targets, srv.URL+p)
	}
	return ValidatePages(t.Context(), nil, targets, ValidateOptions{Checks: rules})
}

func findingsOf(results []PageResult) map[string]int {
	out := map[string]int{}
	for _, r := range results {
		for _, f := range r.Checks {
			out[f.Rule]++
		}
	}
	return out
}

func ranOf(results []PageResult) map[string]bool {
	out := map[string]bool{}
	for _, r := range results {
		for _, id := range r.Ran {
			out[id] = true
		}
	}
	return out
}

const twoImages = `<img src="/image/a"><img src="/image/b" srcset="/image/b-w_100,h_100 1x">`

func TestSubresourcesAStubThatAlwaysAnswersJPEG(t *testing.T) {
	results := imageResults(t, newImageShop(false, map[string]string{"/p/1": twoImages}), false, "/p/1")
	assert.Equal(t, map[string]int{"image-format-avif": 3, "image-format-webp": 3}, findingsOf(results),
		"every image fails avif and webp, jpeg passes")
	ran := ranOf(results)
	assert.True(t, ran["image-format-legacy"] && ran["image-status"])
	assert.False(t, ran["image-vary-accept"], "negotiation is off")

	var first string
	for _, f := range results[0].Checks {
		if f.Rule == "image-format-avif" {
			first = f.URL
			assert.Equal(t, results[0].URL, f.Source)
			assert.Equal(t, []string{"req-10", "Req-65.1"}, f.Tags)
			break
		}
	}
	assert.Contains(t, first, "/image/a")

	results = imageResults(t, newImageShop(false, map[string]string{"/p/1": twoImages}), true, "/p/1")
	assert.Equal(t, 3, findingsOf(results)["image-vary-accept"], "negotiation is on and the stub sends no Vary")
	assert.True(t, ranOf(results)["image-vary-accept"])
}

func TestSubresourcesAStubThatNegotiates(t *testing.T) {
	results := imageResults(t, newImageShop(true, map[string]string{"/p/1": twoImages}), true, "/p/1")
	assert.Empty(t, findingsOf(results))
	for _, id := range []string{"image-format-avif", "image-format-webp", "image-format-legacy", "image-vary-accept", "image-status"} {
		assert.True(t, ranOf(results)[id], id)
	}
}

func TestSubresourcesAreFetchedOncePerDistinctHeaderSet(t *testing.T) {
	shop := newImageShop(true, map[string]string{
		"/p/1": `<img src="/image/a">`,
		"/p/2": `<img src="/image/a">`,
		"/p/3": `<img src="/image/a">`,
	})
	results := imageResults(t, shop, true, "/p/1", "/p/2", "/p/3")
	assert.Empty(t, findingsOf(results))
	// four rules with their own Accept header, image-status sends the default one
	assert.Len(t, shop.hits, 5)
	for key, n := range shop.hits {
		assert.Equal(t, 1, n, key)
	}
	assert.Positive(t, len(results[0].Ran))
	assert.Empty(t, results[1].Ran, "the first page in sorted order owns the url, the others referenced it too")
}

func TestSubresourceRulesDoNotRunOnAPageWithoutImages(t *testing.T) {
	results := imageResults(t, newImageShop(true, map[string]string{"/p/1": `<p>no images</p>`}), true, "/p/1")
	assert.Empty(t, results[0].Ran)
	assert.Empty(t, results[0].Checks)
}

func TestSubresourceThatCannotBeFetchedIsAFinding(t *testing.T) {
	results := imageResults(t, newImageShop(false, map[string]string{"/p/1": `<img src="http://127.0.0.1:1/image/a">`}), false, "/p/1")
	require.NotEmpty(t, results[0].Checks)
	assert.Contains(t, results[0].Checks[0].Message, "request failed")
	assert.Equal(t, "http://127.0.0.1:1/image/a", results[0].Checks[0].URL)
}

func TestSubresourcesHonorTheSample(t *testing.T) {
	shop := newImageShop(false, map[string]string{"/p/1": `<img src="/image/3"><img src="/image/1"><img src="/image/2">`})
	srv := serve(t, shop)
	rules, err := sitecheck.Load([]byte("rules:\n  - {id: s, type: subresource, select: [img], sample: 2, check: status, expect: ['404']}\n"))
	require.NoError(t, err)
	results := ValidatePages(t.Context(), nil, []string{srv.URL + "/p/1"}, ValidateOptions{Checks: rules})
	urls := make([]string, 0, len(results[0].Checks))
	for _, f := range results[0].Checks {
		urls = append(urls, strings.TrimPrefix(f.URL, srv.URL))
	}
	assert.Equal(t, []string{"/image/1", "/image/2"}, urls)
}

func TestValidatePagesGroupPerTarget(t *testing.T) {
	dir := t.TempDir()
	writeShape(t, dir, "groups/pdp.semanticshape.html", `<html><body><h1/></body></html>`)
	writeShape(t, dir, "groups/plp.semanticshape.html", `<html><body><h2/></body></html>`)
	writeShape(t, dir, "default.semanticshape.html", `<html><body><h3/></body></html>`)
	srv := serve(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("X-Group", "plp")
		_, _ = w.Write([]byte(`<html><body><h1>x</h1></body></html>`))
	}))
	root := loadRoot(t, dir)
	targets := []string{srv.URL + "/p/1", srv.URL + "/c/1", srv.URL + "/other", srv.URL + "/hdr"}
	opts := ValidateOptions{GroupHeader: "X-Group", Groups: map[string]string{targets[0]: "pdp", targets[1]: "plp"}}

	groups := func(o ValidateOptions) (out []string) {
		for _, r := range ValidatePages(t.Context(), root, targets, o) {
			out = append(out, r.Group)
		}
		return out
	}
	assert.Equal(t, []string{"pdp", "plp", "plp", "plp"}, groups(opts), "targets outside the map take the header")
	opts.Group = "pdp"
	assert.Equal(t, []string{"pdp", "plp", "pdp", "pdp"}, groups(opts), "Groups wins over Group, Group over the header")
	assert.Equal(t, []string{"default", "default", "default", "default"}, groups(ValidateOptions{}))

	results := ValidatePages(t.Context(), root, targets[:2], ValidateOptions{Groups: map[string]string{targets[0]: "pdp", targets[1]: "plp"}})
	assert.Empty(t, results[0].Report.Findings, "the pdp shape wants an h1")
	assert.NotEmpty(t, results[1].Report.Findings, "the plp shape wants an h2")
}

const crossChecks = `
rules:
  - id: image-url-same-across-languages
    tags: [req-10, Req-64.8]
    type: cross-page
    group-by: '^(?:/(?:fr|it))?(/p/\d+)$'
    select: "main img"
    attr: src
    expect: same
`

func crossResults(t *testing.T, pages map[string]string, targets ...string) []PageResult {
	t.Helper()
	srv := serve(t, newImageShop(false, pages))
	rules, err := sitecheck.Load([]byte(crossChecks))
	require.NoError(t, err)
	for i, p := range targets {
		targets[i] = srv.URL + p
	}
	return ValidatePages(t.Context(), nil, targets, ValidateOptions{Checks: rules})
}

func TestCrossPageSameImagesPass(t *testing.T) {
	same := `<main><img src="/image/a"><img src="/image/b"></main>`
	results := crossResults(t, map[string]string{"/p/1": same, "/fr/p/1": same, "/it/p/1": same}, "/p/1", "/fr/p/1", "/it/p/1")
	assert.Empty(t, findingsOf(results))
	for _, r := range results {
		assert.Equal(t, []string{"image-url-same-across-languages"}, r.Ran, r.URL)
	}
}

func TestCrossPageNamesThePageThatDiffers(t *testing.T) {
	same := `<main><img src="/image/a"></main>`
	results := crossResults(t, map[string]string{
		"/p/1": same, "/it/p/1": same, "/fr/p/1": `<main><img src="/image/a"><img src="/image/extra"></main>`,
	}, "/p/1", "/fr/p/1", "/it/p/1")
	require.Empty(t, results[0].Checks)
	require.Empty(t, results[2].Checks)
	require.Len(t, results[1].Checks, 1)
	f := results[1].Checks[0]
	assert.Equal(t, results[1].URL, f.URL)
	assert.Contains(t, f.Message, "/p/1")
	assert.Contains(t, f.Message, "extra [/image/extra]")
	assert.Equal(t, []string{"req-10", "Req-64.8"}, f.Tags)
}

func TestCrossPageIgnoresPagesOutsideTheGroupingAndSingles(t *testing.T) {
	results := crossResults(t, map[string]string{
		"/p/1": `<main><img src="/image/a"></main>`, "/p/2": `<main><img src="/image/b"></main>`, "/about": `<main></main>`,
	}, "/p/1", "/p/2", "/about")
	assert.Empty(t, findingsOf(results))
	for _, r := range results {
		assert.Empty(t, r.Ran, r.URL)
	}
}

package ci

import (
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/foomo/walker/go/internal/sitecheck"
)

const maxSitemapTargetDepth = 2

// SitemapTargets are the urls the sitemaps list, in document order and without
// repeats: the locs of a urlset, or of every sitemap of an index, two levels
// deep. sample keeps the first sample locs of each urlset, 0 keeps them all.
// A sitemap that cannot be loaded or read is an error, there is nothing to
// say about the pages it would have listed.
func SitemapTargets(sitemaps []string, sample int, opts ValidateOptions) ([]string, error) {
	opts = opts.withDefaults()
	client := opts.httpClient()
	var out []string
	seen := map[string]bool{}
	var walk func(target string, depth int) error
	walk = func(target string, depth int) error {
		resp, err := get(client, target, opts)
		if err != nil {
			return fmt.Errorf("sitemap %s: %w", target, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return fmt.Errorf("sitemap %s: %d %s", target, resp.StatusCode, http.StatusText(resp.StatusCode))
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
		if err != nil {
			return fmt.Errorf("sitemap %s: %w", target, err)
		}
		locs, index, err := sitecheck.SitemapLocs(body)
		if err != nil {
			return fmt.Errorf("sitemap %s: %w", target, err)
		}
		if !index && sample > 0 && len(locs) > sample {
			locs = locs[:sample]
		}
		for _, loc := range locs {
			abs, err := resp.Request.URL.Parse(loc)
			if err != nil {
				return fmt.Errorf("sitemap %s: %w", target, err)
			}
			switch {
			case index && depth < maxSitemapTargetDepth:
				if err := walk(abs.String(), depth+1); err != nil {
					return err
				}
			case !index && !seen[abs.String()]:
				seen[abs.String()] = true
				out = append(out, abs.String())
			}
		}
		return nil
	}
	for _, s := range sitemaps {
		if _, err := url.Parse(s); err != nil {
			return nil, fmt.Errorf("sitemap %s: %w", s, err)
		}
		if err := walk(s, 0); err != nil {
			return nil, err
		}
	}
	return out, nil
}

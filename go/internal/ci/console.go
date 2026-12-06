package ci

import (
	"context"
	"net/http"
	"sync"

	"github.com/foomo/walker/go/internal/sitecheck"
)

// ConsoleRenderer is a Renderer that can also tell what the page wrote to the
// browser console. Chrome is one, Lightpanda is not.
type ConsoleRenderer interface {
	Renderer
	Console(ctx context.Context, target string, header http.Header) ([]sitecheck.ConsoleMessage, error)
}

const errNoConsole = "the rule reads the browser console, which takes Chrome (--chrome); Lightpanda does not log it"

// checkConsole loads the selected pages in the browser and judges what they
// logged. Without a browser that can tell, each console rule fails once, on its
// first page.
func checkConsole(rules *sitecheck.Rules, results []PageResult, opts ValidateOptions) {
	urls, byPage := loadedURLs(results)
	targets := rules.SelectPages("console", urls)
	if len(targets) == 0 {
		return
	}
	renderer, ok := opts.Renderer.(ConsoleRenderer)
	if !ok {
		reported := map[string]bool{}
		for _, t := range targets {
			if !reported[t.Rule] {
				reported[t.Rule] = true
				addFindings(&results[byPage[t.URL]], t.Rule, t.Unavailable(errNoConsole))
			}
		}
		return
	}
	header := http.Header{"User-Agent": {opts.Agent}}
	for k, v := range opts.Headers {
		header[http.CanonicalHeaderKey(k)] = v
	}
	type logged struct {
		messages []sitecheck.ConsoleMessage
		err      error
	}
	pages := map[string]*logged{}
	var distinct []string
	for _, t := range targets {
		if pages[t.URL] == nil {
			pages[t.URL] = &logged{}
			distinct = append(distinct, t.URL)
		}
	}
	sem := make(chan struct{}, opts.Concurrency)
	var wg sync.WaitGroup
	for _, u := range distinct {
		p := pages[u]
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			p.messages, p.err = renderer.Console(contextOf(opts), u, header)
		}()
	}
	wg.Wait()
	for _, t := range targets {
		p, res := pages[t.URL], &results[byPage[t.URL]]
		if p.err != nil {
			addFindings(res, t.Rule, t.Failed("console", p.err))
			continue
		}
		addFindings(res, t.Rule, t.CheckConsole(p.messages)...)
	}
}

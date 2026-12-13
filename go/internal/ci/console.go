package ci

import (
	"context"
	"net/http"

	"github.com/foomo/walker/go/internal/sitecheck"
)

// ConsoleRenderer is a Renderer that can also tell what the page wrote to the
// browser console. Chrome is one, Lightpanda is not.
type ConsoleRenderer interface {
	Renderer
	Console(ctx context.Context, target string, header http.Header) ([]sitecheck.ConsoleMessage, error)
}

// checkConsole loads the selected pages in the browser and judges what they
// logged. Without a browser that can tell, each console rule fails once, on its
// first page.
func (s *session) checkConsole(ctx context.Context, results []PageResult) {
	urls, byPage := loadedURLs(results)
	targets := s.opts.Checks.SelectPages(sitecheck.RuleTypeConsole, urls)
	if len(targets) == 0 {
		return
	}
	renderer, ok := s.opts.Renderer.(ConsoleRenderer)
	if !ok {
		failUnavailable(results, byPage, targets, noConsole)
		return
	}
	type logged struct {
		messages []sitecheck.ConsoleMessage
		err      error
	}
	distinct, index := distinctURLs(targets)
	header := s.browserHeader(true)
	pages := make([]logged, len(distinct))
	forEach(s.opts.Concurrency, distinct, func(i int, u string) {
		pages[i].messages, pages[i].err = renderer.Console(ctx, u, header)
	})
	for _, t := range targets {
		p, res := pages[index[t.URL]], &results[byPage[t.URL]]
		if p.err != nil {
			addFindings(res, t.Rule, t.Failed("console", p.err))
			continue
		}
		addFindings(res, t.Rule, t.CheckConsole(p.messages)...)
	}
}

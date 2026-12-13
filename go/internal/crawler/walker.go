// Package crawler is the crawl engine: one Walker owns all crawl state in its
// scrape loop, its public methods talk to the loop over channels.
package crawler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/config"
	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
	"github.com/temoto/robotstxt"
)

// ErrStopped is the error of a walk on a walker that was stopped
var ErrStopped = errors.New("the walker was stopped")

type LinkListFilterFunc func(baseURL, docURL *url.URL, doc *goquery.Document) (vo.LinkList, error)
type ScrapeFunc func(response *http.Response) (any, error)
type ScrapeResultModifierFunc func(result vo.ScrapeResult) (vo.ScrapeResult, error)
type ValidationFunc func(structure vo.Structure, scrapeData any) (vo.Validations, error)

// Options customize a walk, the zero value is the plain walk
type Options struct {
	// LinkListFilter decides which links of a page are followed, instead of
	// the rules of the config and robots.txt
	LinkListFilter LinkListFilterFunc
	// Scrape extracts custom data from the response of an html page
	Scrape ScrapeFunc
	// Validation judges the structure and the custom data of a page
	Validation ValidationFunc
	// ResultModifier changes a result before it is kept
	ResultModifier ScrapeResultModifierFunc
}

type start struct {
	ctx         context.Context
	conf        config.Config
	baseURL     *url.URL
	robotsGroup *robotstxt.Group
	shapeRoot   *semanticshape.Root
	checks      *sitecheck.Rules
	opts        Options
	reply       chan<- (<-chan vo.Status)
}

type statuses struct {
	complete *vo.Status
	running  *vo.Status
}

// Walker requests carry the channel for their reply, so that concurrent
// callers can not receive each other's answers.
type Walker struct {
	chanResult   chan scrapeResult
	chanStart    chan start
	chanStatus   chan chan<- vo.Status
	chanStatuses chan chan<- statuses
	chanRestart  chan chan<- bool
	chanStop     chan chan<- vo.Status
	// closed, when the scrape loop has stopped
	chanDone chan struct{}
	observer Observer
}

// Observer is told about the events the scrape loop counts - its calls come
// from the loop goroutine and must not block. Everything else about a scrape
// is in the statuses of Statuses.
type Observer interface {
	// Request is a completed request of a page of group with status code
	// code - 0 if it failed
	Request(group string, code int)
	// CycleCompleted is a completed scrape cycle
	CycleCompleted()
	// Overrun is a scrape cycle that took longer than its interval
	Overrun()
}

type nopObserver struct{}

func (nopObserver) Request(string, int) {}
func (nopObserver) CycleCompleted()     {}
func (nopObserver) Overrun()            {}

// New starts the scrape loop of a walker, idle until Walk - observer may be nil
func New(observer Observer) *Walker {
	if observer == nil {
		observer = nopObserver{}
	}
	w := &Walker{
		chanResult:   make(chan scrapeResult),
		chanStart:    make(chan start),
		chanStatus:   make(chan chan<- vo.Status),
		chanStatuses: make(chan chan<- statuses),
		chanRestart:  make(chan chan<- bool),
		chanStop:     make(chan chan<- vo.Status),
		chanDone:     make(chan struct{}),
		observer:     observer,
	}
	go newLoop(w).run()
	return w
}

// Walk starts walking - the returned channel receives the status of every
// completed scrape cycle. Receiving is optional: the channel only buffers the
// latest completed cycle, older ones are dropped, if they were not received.
// The shape root and the checks file of conf are loaded here. The walk ends
// when ctx is done, as with Stop.
func (w *Walker) Walk(ctx context.Context, conf *config.Config, opts Options) (<-chan vo.Status, error) {
	var shapeRoot *semanticshape.Root
	if conf.ShapeRoot != "" {
		root, err := semanticshape.LoadRoot(conf.ShapeRoot)
		if err != nil {
			return nil, err
		}
		shapeRoot = root
	}
	var checks *sitecheck.Rules
	if conf.Checks != "" {
		rules, err := sitecheck.LoadFile(conf.Checks)
		if err != nil {
			return nil, err
		}
		checks = rules
	}
	return w.WalkLoaded(ctx, conf, shapeRoot, checks, opts)
}

// WalkLoaded is Walk with a shape root and checks that are loaded already, nil
// for none. ShapeRoot and Checks of conf are ignored.
func (w *Walker) WalkLoaded(
	ctx context.Context,
	conf *config.Config,
	shapeRoot *semanticshape.Root,
	checks *sitecheck.Rules,
	opts Options,
) (<-chan vo.Status, error) {
	baseURL, err := url.Parse(conf.Target.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("target %q: %w", conf.Target.BaseURL, err)
	}
	var robotsGroup *robotstxt.Group
	if !conf.IgnoreRobots {
		robotsGroup, err = allowedByRobots(ctx, conf)
		if err != nil {
			return nil, err
		}
	}
	reply := make(chan (<-chan vo.Status), 1)
	select {
	case w.chanStart <- start{
		ctx:         ctx,
		conf:        *conf,
		baseURL:     baseURL,
		robotsGroup: robotsGroup,
		shapeRoot:   shapeRoot,
		checks:      checks,
		opts:        opts,
		reply:       reply,
	}:
		return <-reply, nil
	case <-w.chanDone:
		return nil, ErrStopped
	}
}

// allowedByRobots reads the robots.txt of the target - it is an error, if it
// keeps the agent away from a start path.
func allowedByRobots(ctx context.Context, conf *config.Config) (*robotstxt.Group, error) {
	data, err := getRobotsData(ctx, newRobotsClient(), conf.Agent, conf.Target.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("robots.txt of %s: %w", conf.Target.BaseURL, err)
	}
	group := data.FindGroup(conf.Agent)
	var forbidden []string
	for _, p := range conf.Target.Paths {
		if !group.Test(p) {
			forbidden = append(forbidden, p)
		}
	}
	if len(forbidden) > 0 {
		return nil, fmt.Errorf("robots.txt does not allow access to the following path (you can either ignore robots or try as a different user agent): %s", strings.Join(forbidden, ", "))
	}
	return group, nil
}

// Stop ends the walk and the scrape loop and returns the status of the
// current cycle - the zero status, if the walker was stopped before.
func (w *Walker) Stop() vo.Status {
	status, _ := ask(w, w.chanStop)
	return status
}

// Restart starts a new scrape cycle right away - a running cycle is
// aborted, the wait for a scheduled one ends. False, if there is no walk to
// restart.
func (w *Walker) Restart() bool {
	restarted, _ := ask(w, w.chanRestart)
	return restarted
}

// Status returns the status of the current cycle - once a cycle has
// completed and walker waits for the next one, it is that completed cycle
// with Running == false. It is the zero status, once the walker was stopped.
func (w *Walker) Status() vo.Status {
	status, _ := ask(w, w.chanStatus)
	return status
}

// Statuses returns the last completed cycle and the cycle in progress,
// either one is nil if there is none - both are nil, once the walker was stopped
func (w *Walker) Statuses() (complete, running *vo.Status) {
	st, _ := ask(w, w.chanStatuses)
	return st.complete, st.running
}

// ask sends a request to the scrape loop and waits for its reply - false, if
// the loop has stopped. The loop answers every request it has received.
func ask[T any](w *Walker, requests chan<- chan<- T) (T, bool) {
	reply := make(chan T, 1)
	select {
	case requests <- reply:
		return <-reply, true
	case <-w.chanDone:
		var zero T
		return zero, false
	}
}

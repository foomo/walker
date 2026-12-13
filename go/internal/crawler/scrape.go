package crawler

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/foomo/walker/go/internal/sitecheck"
	"github.com/foomo/walker/go/internal/vo"
)

// as in ci: a page larger than this is an error, not a truncated document
const maxBodyBytes = 32 << 20

// scraper is what the requests of a walk share
type scraper struct {
	baseURL        *url.URL
	groupHeader    string
	scrapeFunc     ScrapeFunc
	validationFunc ValidationFunc
	shapeRoot      *semanticshape.Root
	checks         *sitecheck.Rules
	robots         *sitecheck.RobotsCache
}

type scrapeResult struct {
	result vo.ScrapeResult
	client *poolClient
	// doc and docURL are set for an html page without an error
	doc    *goquery.Document
	docURL *url.URL
}

// scrape requests targetURL - what went wrong is the Error of the result, next
// to everything that was found until then.
func (s *scraper) scrape(ctx context.Context, pc *poolClient, targetURL string) scrapeResult {
	r := scrapeResult{
		result: vo.ScrapeResult{TargetURL: targetURL, Group: "default"},
		client: pc,
	}
	doc, docURL, err := s.load(ctx, pc, targetURL, &r.result)
	if err != nil {
		r.result.Error = err.Error()
		return r
	}
	r.doc, r.docURL = doc, docURL
	return r
}

func (s *scraper) load(ctx context.Context, pc *poolClient, targetURL string, result *vo.ScrapeResult) (*goquery.Document, *url.URL, error) {
	start := time.Now()
	redirects := []vo.Redirect{}
	ttfb := &ttfbTrace{}
	reqCtx := httptrace.WithClientTrace(context.WithValue(ctx, redirectsKey{}, &redirects), ttfb.clientTrace())
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, nil, err
	}
	if s.baseURL.User != nil {
		req.URL.User = s.baseURL.User
	}
	req.Header.Set("User-Agent", pc.agent)
	resp, err := pc.client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	result.Duration = time.Since(start)
	result.TTFB = ttfb.get()
	result.Code = resp.StatusCode
	result.Status = resp.Status
	result.Redirects = redirects
	if s.checks != nil {
		result.Evidence = sitecheck.BuildEvidence(resp, s.checks.HeaderNames())
		outcome := s.checks.CheckResponse(*result.Evidence, sitecheck.KindPage)
		result.Checks, result.RulesRun = outcome.Findings, outcome.Ran
		result.Hosts = s.checks.HostsOf(result.Evidence, nil, nil)
	}
	result.ContentType = resp.Header.Get("Content-type")
	if s.groupHeader != "" {
		if group := resp.Header.Get(s.groupHeader); group != "" {
			result.Group = group
		}
		if strings.HasSuffix(result.Group, "/") {
			result.Group += "index"
		}
	}
	if !strings.Contains(result.ContentType, "html") {
		return nil, req.URL, nil
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if len(body) > maxBodyBytes {
		return nil, nil, fmt.Errorf("the page is larger than %d MiB", maxBodyBytes>>20)
	}
	if s.shapeRoot != nil {
		report, errValidate := s.shapeRoot.Validate(result.Group, body)
		result.ValidationReport = report
		if errValidate != nil {
			result.ValidationError = errValidate.Error()
		}
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	if s.checks != nil {
		s.check(ctx, doc, resp, targetURL, result)
	}
	result.Links, result.NormalizedLinks = extractLinks(doc, s.baseURL)
	result.Structure = ExtractStructure(doc)

	if s.scrapeFunc != nil {
		resp.Body = io.NopCloser(bytes.NewReader(body))
		data, err := s.scrapeFunc(resp)
		if err != nil {
			return nil, nil, err
		}
		result.Data = data
	}
	if s.validationFunc != nil {
		validations, err := s.validationFunc(result.Structure, result.Data)
		if err != nil {
			return nil, nil, err
		}
		result.Validations = validations
	}
	return doc, req.URL, nil
}

func (s *scraper) check(ctx context.Context, doc *goquery.Document, resp *http.Response, targetURL string, result *vo.ScrapeResult) {
	pageURL := *resp.Request.URL
	pageURL.User = nil
	page := sitecheck.PageContext{Status: resp.StatusCode, Evidence: result.Evidence}
	if s.robots != nil {
		page.Robots = s.robots.For
	}
	outcome := s.checks.CheckPage(ctx, doc, &pageURL, page)
	result.Checks = append(result.Checks, outcome.Findings...)
	result.RulesRun = append(result.RulesRun, outcome.Ran...)
	result.Hosts = s.checks.HostsOf(result.Evidence, doc, &pageURL)
	result.Subresources = s.checks.CollectSubresources(doc, &pageURL)
	result.LinkSets = s.checks.CollectLinkSets(doc, &pageURL)
	result.RefSets = s.checks.CollectRefs(doc, &pageURL)
	if requested, err := url.Parse(targetURL); err == nil {
		result.CrossPage = s.checks.CollectCrossPage(doc, requested)
	}
}

// ttfbTrace measures the time to first byte of the last request of a redirect
// chain: the trace hooks run for every hop, each hop restarts the clock.
type ttfbTrace struct {
	mu        sync.Mutex
	hopStart  time.Time
	firstByte time.Duration
}

func (t *ttfbTrace) clientTrace() *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		GetConn: func(string) {
			t.mu.Lock()
			t.hopStart = time.Now()
			t.firstByte = 0
			t.mu.Unlock()
		},
		GotFirstResponseByte: func() {
			t.mu.Lock()
			t.firstByte = time.Since(t.hopStart)
			t.mu.Unlock()
		},
	}
}

func (t *ttfbTrace) get() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.firstByte
}

func extractLinks(doc *goquery.Document, baseURL *url.URL) (linkList, normalizedLinkList vo.LinkList) {
	linkList = vo.LinkList{}
	if canonical, ok := doc.Find("link[rel=canonical]").First().Attr("href"); ok {
		linkList[canonical]++
	}
	countLink := func(_ int, s *goquery.Selection) {
		if href, ok := s.Attr("href"); ok && href != "" {
			linkList[href]++
		}
	}
	doc.Find("a").Each(countLink)
	doc.Find("noscript").Each(func(_ int, s *goquery.Selection) {
		if hidden, err := goquery.NewDocumentFromReader(strings.NewReader(s.Text())); err == nil {
			hidden.Find("a").Each(countLink)
		}
	})

	normalizedLinkList = vo.LinkList{}
	for link, count := range linkList {
		if normalized, err := NormalizeLink(baseURL, link); err == nil {
			normalizedLinkList[normalized.String()] = count
		}
	}
	return linkList, normalizedLinkList
}

package ci

import (
	"context"
	"crypto/tls"
	"net/http"
	"sync"
	"time"
)

// session is what the requests of one run share: the options with their
// defaults and one http client, so the phases of a run reuse its connections.
type session struct {
	opts   ValidateOptions
	client *http.Client
}

func newSession(opts ValidateOptions) *session {
	opts = opts.withDefaults()
	return &session{opts: opts, client: opts.httpClient()}
}

func (opts ValidateOptions) withDefaults() ValidateOptions {
	if opts.Agent == "" {
		opts.Agent = "foomo-walker"
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 30 * time.Second
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 4
	}
	return opts
}

func (opts ValidateOptions) httpClient() *http.Client {
	if opts.Client != nil {
		return opts.Client
	}
	transport := newTransport()
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: opts.Insecure}
	return &http.Client{Timeout: opts.Timeout, Transport: transport}
}

// newTransport is a copy of the default transport; a program that uses the
// library may have replaced http.DefaultTransport with something else.
func newTransport() *http.Transport {
	if transport, ok := http.DefaultTransport.(*http.Transport); ok {
		return transport.Clone()
	}
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
}

func (s *session) get(ctx context.Context, target string) (*http.Response, error) {
	return s.getWith(ctx, target, nil)
}

// getWith is get with request headers that replace the ones of the options
func (s *session) getWith(ctx context.Context, target string, headers http.Header) (*http.Response, error) {
	req, err := s.newRequest(ctx, target, headers)
	if err != nil {
		return nil, err
	}
	return s.client.Do(req)
}

func (s *session) newRequest(ctx context.Context, target string, headers http.Header) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", s.opts.Agent)
	for k, v := range s.opts.Headers {
		req.Header[http.CanonicalHeaderKey(k)] = v
	}
	for k, v := range headers {
		req.Header[http.CanonicalHeaderKey(k)] = v
	}
	return req, nil
}

// browserHeader is what a browser sends for the run: its user agent and, if
// asked for, its request headers
func (s *session) browserHeader(withHeaders bool) http.Header {
	header := http.Header{"User-Agent": {s.opts.Agent}}
	if withHeaders {
		for k, v := range s.opts.Headers {
			header[http.CanonicalHeaderKey(k)] = v
		}
	}
	return header
}

// forEach calls fn for every item, at most limit at a time, and returns once
// all calls are done
func forEach[T any](limit int, items []T, fn func(i int, item T)) {
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for i, item := range items {
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			fn(i, item)
		})
	}
	wg.Wait()
}

package ci

import (
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/foomo/walker/go/internal/semanticshape"
)

const (
	defaultGroup = "default"
	maxBodyBytes = 32 << 20
)

type ValidateOptions struct {
	// Group applies to every target; empty takes it from the response header
	// GroupHeader, then "default"
	Group       string
	GroupHeader string
	Agent       string
	Headers     http.Header
	Timeout     time.Duration
	// Insecure turns TLS verification off
	Insecure    bool
	Concurrency int
}

// ValidatePages validates every target, an http(s) url or a file, against
// root. The results have the order of the targets.
func ValidatePages(root *semanticshape.Root, targets []string, opts ValidateOptions) []PageResult {
	if opts.Agent == "" {
		opts.Agent = "foomo-walker"
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 30 * time.Second
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 4
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: opts.Insecure}
	client := &http.Client{Timeout: opts.Timeout, Transport: transport}

	results := make([]PageResult, len(targets))
	sem := make(chan struct{}, opts.Concurrency)
	var wg sync.WaitGroup
	for i, target := range targets {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = validatePage(root, client, target, opts)
		}()
	}
	wg.Wait()
	return results
}

type loaded struct {
	body   []byte
	status int
	// group is the value of the group header, empty for files
	group string
}

func validatePage(root *semanticshape.Root, client *http.Client, target string, opts ValidateOptions) PageResult {
	res := PageResult{URL: target}
	var (
		page loaded
		err  error
	)
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		page, err = fetch(client, target, opts)
	} else {
		page.body, err = os.ReadFile(target)
	}
	res.Status = page.status
	if err != nil {
		res.State, res.Reason = StateError, err.Error()
		return res
	}
	group := opts.Group
	if group == "" {
		group = page.group
	}
	if group == "" {
		group = defaultGroup
	}
	res.Group = group
	report, err := root.Validate(group, page.body)
	if err != nil {
		res.State, res.Reason = StateError, err.Error()
		return res
	}
	res.State, res.Report = StateValidated, report
	return res
}

func fetch(client *http.Client, target string, opts ValidateOptions) (loaded, error) {
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return loaded{}, err
	}
	req.Header.Set("User-Agent", opts.Agent)
	for k, v := range opts.Headers {
		req.Header[http.CanonicalHeaderKey(k)] = v
	}
	resp, err := client.Do(req)
	if err != nil {
		return loaded{}, err
	}
	defer resp.Body.Close()
	page := loaded{status: resp.StatusCode}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return page, fmt.Errorf("the page returned %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.Contains(strings.ToLower(ct), "html") {
		return page, fmt.Errorf("the page is not html, its content type is %q", ct)
	}
	if opts.GroupHeader != "" {
		page.group = resp.Header.Get(opts.GroupHeader)
		if strings.HasSuffix(page.group, "/") {
			page.group += "index"
		}
	}
	page.body, err = io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return page, err
	}
	if len(page.body) > maxBodyBytes {
		return page, fmt.Errorf("the page is larger than %d MiB", maxBodyBytes>>20)
	}
	return page, nil
}

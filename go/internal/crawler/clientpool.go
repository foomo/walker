package crawler

import (
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/cookiejar"
	"time"

	"github.com/foomo/walker/go/internal/vo"
)

type poolClient struct {
	agent  string
	client *http.Client
	busy   bool
}

type clientPool struct {
	agent       string
	concurrency int
	useCookies  bool
	http2       bool
	clients     []*poolClient
}

// redirectsKey is the context key of the *[]vo.Redirect a request records
// its redirects in
type redirectsKey struct{}

func recordRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > 9 {
		return errors.New("stopped after 10 redirects")
	}
	if redirects, ok := req.Context().Value(redirectsKey{}).(*[]vo.Redirect); ok {
		*redirects = append(*redirects, vo.Redirect{
			Code: req.Response.StatusCode,
			URL:  req.URL.String(),
		})
	}
	return nil
}

// newClientPool builds the clients of a walk. A transport with its own dialer
// and TLS config speaks HTTP/1.1 only, unless it is told to attempt HTTP/2.
func newClientPool(concurrency int, agent string, useCookies, http2 bool) *clientPool {
	clients := make([]*poolClient, concurrency)
	for i := range clients {
		client := &http.Client{
			Timeout: time.Second * 10,
			Transport: &http.Transport{
				DialContext: (&net.Dialer{
					Timeout:   5 * time.Second,
					KeepAlive: 5 * time.Second,
				}).DialContext,
				MaxIdleConns:          100,
				MaxIdleConnsPerHost:   50,
				IdleConnTimeout:       15 * time.Second,
				TLSHandshakeTimeout:   5 * time.Second,
				ExpectContinueTimeout: 1 * time.Second,
				ForceAttemptHTTP2:     http2,
				TLSClientConfig:       &tls.Config{InsecureSkipVerify: true},
			},
			CheckRedirect: recordRedirect,
		}
		if useCookies {
			client.Jar, _ = cookiejar.New(nil)
		}
		clients[i] = &poolClient{client: client, agent: agent}
	}
	return &clientPool{
		agent:       agent,
		concurrency: concurrency,
		clients:     clients,
		useCookies:  useCookies,
		http2:       http2,
	}
}

func (p *clientPool) free() *poolClient {
	for _, client := range p.clients {
		if !client.busy {
			return client
		}
	}
	return nil
}

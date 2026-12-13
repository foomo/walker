package crawler

import (
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"time"

	"github.com/temoto/robotstxt"
)

const maxRobotsBytes = 1 << 20

// newRobotsClient is the client for robots.txt files - like the clients of
// the pool it does not verify certificates
func newRobotsClient() *http.Client {
	return &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
	}
}

func fetchRobots(ctx context.Context, client *http.Client, agent, robotsURL string) (status int, body []byte, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, robotsURL, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", agent)
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err = io.ReadAll(io.LimitReader(resp.Body, maxRobotsBytes))
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, body, nil
}

func getRobotsData(ctx context.Context, client *http.Client, agent, baseURL string) (*robotstxt.RobotsData, error) {
	status, body, err := fetchRobots(ctx, client, agent, baseURL+"/robots.txt")
	if err != nil {
		return nil, err
	}
	return robotstxt.FromStatusAndBytes(status, body)
}

package crawler

import (
	"crypto/tls"
	"io"
	"net/http"
	"time"

	"github.com/foomo/walker/go/internal/sitecheck"
)

const checksRobotsTTL = 10 * time.Minute

// newChecksRobots reads the robots.txt the page rules of the site checks ask
// about (when: robots). It is a cache of its own, apart from the one that
// filters links, which reads the target's file once per walk.
func newChecksRobots(agent string) *sitecheck.RobotsCache {
	client := &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
	}
	return sitecheck.NewRobotsCache(func(robotsURL string) (*sitecheck.Robots, error) {
		req, err := http.NewRequest(http.MethodGet, robotsURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", agent)
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return nil, err
		}
		return sitecheck.ParseRobots(resp.StatusCode, body)
	}, checksRobotsTTL)
}

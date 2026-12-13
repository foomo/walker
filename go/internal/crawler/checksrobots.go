package crawler

import (
	"context"
	"time"

	"github.com/foomo/walker/go/internal/sitecheck"
)

const checksRobotsTTL = 10 * time.Minute

// newChecksRobots reads the robots.txt the page rules of the site checks ask
// about (when: robots). It is a cache of its own, apart from the one that
// filters links, which reads the target's file once per walk.
func newChecksRobots(agent string) *sitecheck.RobotsCache {
	client := newRobotsClient()
	return sitecheck.NewRobotsCache(func(ctx context.Context, robotsURL string) (*sitecheck.Robots, error) {
		status, body, err := fetchRobots(ctx, client, agent, robotsURL)
		if err != nil {
			return nil, err
		}
		return sitecheck.ParseRobots(status, body)
	}, checksRobotsTTL)
}

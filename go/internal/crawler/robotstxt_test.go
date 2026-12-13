package crawler

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type closeRecorder struct {
	io.Reader
	closed bool
}

func (c *closeRecorder) Close() error {
	c.closed = true
	return nil
}

func TestGetRobotsDataClosesTheBodyAndSendsTheAgent(t *testing.T) {
	body := &closeRecorder{Reader: strings.NewReader("User-agent: *\nDisallow: /private\n")}
	var requested, agent string
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		requested, agent = req.URL.String(), req.Header.Get("User-Agent")
		return &http.Response{StatusCode: http.StatusOK, Request: req, Header: http.Header{}, Body: body}, nil
	})}

	data, err := getRobotsData(t.Context(), client, "walker-test", "https://shop.test")
	require.NoError(t, err)

	assert.Equal(t, "https://shop.test/robots.txt", requested)
	assert.Equal(t, "walker-test", agent)
	assert.False(t, data.FindGroup("walker-test").Test("/private/page"))
	assert.True(t, data.FindGroup("walker-test").Test("/open"))
	assert.True(t, body.closed, "the response body must be closed")
}

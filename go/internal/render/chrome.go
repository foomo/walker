// Package render loads pages in a headless Chrome, scripts included, for the
// checks that compare the raw html with the rendered page.
package render

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/foomo/walker/go/internal/sitecheck"
)

// Viewport is the window size of the browser, 0 leaves Chrome's default.
type Viewport struct{ Width, Height int }

// Chrome renders with a Chrome or Chromium binary, one process per page and
// a fresh profile each, so no cookie or consent carries over.
type Chrome struct {
	// Path is the binary
	Path string
	// Budget is how much script time the page gets (--virtual-time-budget):
	// timers run ahead, the page is not waited for in real time
	Budget time.Duration
	// Timeout stops a page that does not finish, 0 is a minute
	Timeout time.Duration
	// Insecure accepts any certificate
	Insecure bool
	// Args are more command line flags, such as --no-sandbox in a container
	Args []string
	// Viewport is the window size; scripts that read it, such as a menu built
	// for small screens, see it
	Viewport Viewport
}

var candidates = []string{
	"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome",
	"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	"/Applications/Chromium.app/Contents/MacOS/Chromium",
}

// Find returns the path of a Chrome: the one named (a path or a name on PATH),
// else $CHROME_BIN, else the usual names and places.
func Find(name string) (string, error) {
	if name == "" || name == "auto" {
		name = os.Getenv("CHROME_BIN")
	}
	if name != "" {
		path, err := exec.LookPath(name)
		if err != nil {
			return "", fmt.Errorf("chrome %q: %w", name, err)
		}
		return path, nil
	}
	for _, c := range candidates {
		if path, err := exec.LookPath(c); err == nil {
			return path, nil
		}
	}
	return "", errors.New("no Chrome or Chromium found, name one with --chrome or $CHROME_BIN")
}

// New finds the browser and returns a renderer for it.
func New(name string) (*Chrome, error) {
	path, err := Find(name)
	if err != nil {
		return nil, err
	}
	return &Chrome{Path: path}, nil
}

// Render returns the html of the page after its scripts ran. Of the header only
// the user agent is used, Chrome takes no other request header on its command line.
func (c *Chrome) Render(ctx context.Context, target string, header http.Header) ([]byte, error) {
	html, _, err := c.run(ctx, target, header, false)
	return html, err
}

// Console loads the page like Render and returns what it wrote to the console,
// the warnings of the browser itself included (a preload that was not used).
// Chrome does not tell the level of a message of a web page on its command
// line, so the messages are all there is, judged by their text.
func (c *Chrome) Console(ctx context.Context, target string, header http.Header) ([]sitecheck.ConsoleMessage, error) {
	_, stderr, err := c.run(ctx, target, header, true)
	if err != nil {
		return nil, err
	}
	return parseConsole(stderr), nil
}

func (c *Chrome) run(ctx context.Context, target string, header http.Header, logConsole bool) (html []byte, stderrOut string, err error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = time.Minute
	}
	budget := c.Budget
	if budget <= 0 {
		budget = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	profile, err := os.MkdirTemp("", "walker-chrome-")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(profile)

	args := []string{
		"--headless=new", "--disable-gpu", "--hide-scrollbars", "--mute-audio",
		"--no-first-run", "--no-default-browser-check", "--disable-extensions",
		"--user-data-dir=" + profile,
		"--virtual-time-budget=" + strconv.Itoa(int(budget.Milliseconds())),
		"--dump-dom",
	}
	if logConsole {
		args = append(args, "--enable-logging=stderr", "--v=0")
	}
	if ua := header.Get("User-Agent"); ua != "" {
		args = append(args, "--user-agent="+ua)
	}
	if c.Insecure {
		args = append(args, "--ignore-certificate-errors")
	}
	if c.Viewport.Width > 0 && c.Viewport.Height > 0 {
		args = append(args, "--window-size="+strconv.Itoa(c.Viewport.Width)+","+strconv.Itoa(c.Viewport.Height))
	}
	args = append(append(args, c.Args...), target)

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, c.Path, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, "", fmt.Errorf("render %s: %w", target, ctx.Err())
		}
		return nil, "", fmt.Errorf("render %s: %w: %s", target, err, lastLine(stderr.String()))
	}
	if stdout.Len() == 0 {
		return nil, "", fmt.Errorf("render %s: the browser returned no html", target)
	}
	return stdout.Bytes(), stderr.String(), nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

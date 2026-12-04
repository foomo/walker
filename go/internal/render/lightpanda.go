package render

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Lightpanda renders with the Lightpanda browser (`lightpanda fetch --dump
// html`). It is lighter and faster than Chrome but implements only part of the
// web platform, so a page that hydrates in Chrome may not here.
type Lightpanda struct {
	// Path is the binary
	Path string
	// Wait is passed as --wait-ms, 0 leaves Lightpanda's default
	Wait time.Duration
	// Timeout stops a page that does not finish, 0 is a minute
	Timeout time.Duration
	// Insecure turns TLS host verification off
	Insecure bool
	// Args are more command line flags
	Args []string
}

// FindLightpanda returns the path of the binary: the one named (a path or a name
// on PATH), else $LIGHTPANDA_BIN, else lightpanda on PATH.
func FindLightpanda(name string) (string, error) {
	if name == "" || name == "auto" {
		name = os.Getenv("LIGHTPANDA_BIN")
	}
	if name == "" {
		name = "lightpanda"
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("lightpanda %q: %w", name, err)
	}
	return path, nil
}

// NewLightpanda finds the binary and returns a renderer for it.
func NewLightpanda(name string) (*Lightpanda, error) {
	path, err := FindLightpanda(name)
	if err != nil {
		return nil, err
	}
	return &Lightpanda{Path: path}, nil
}

// Render returns the html of the page after its scripts ran. The user agent and
// the other request headers of header are sent; Lightpanda refuses a user agent
// that contains "Mozilla", which is an error here, not a silent default.
func (l *Lightpanda) Render(ctx context.Context, target string, header http.Header) ([]byte, error) {
	timeout := l.Timeout
	if timeout <= 0 {
		timeout = time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	args := []string{"fetch", "--dump", "html"}
	if l.Wait > 0 {
		args = append(args, "--wait-ms", strconv.Itoa(int(l.Wait.Milliseconds())))
	}
	if l.Insecure {
		args = append(args, "--insecure-disable-tls-host-verification")
	}
	if ua := header.Get("User-Agent"); ua != "" {
		if strings.Contains(strings.ToLower(ua), "mozilla") {
			return nil, errors.New("lightpanda refuses a user agent that contains Mozilla, use another --agent")
		}
		args = append(args, "--user-agent", ua)
	}
	names := make([]string, 0, len(header))
	for name := range header {
		if !strings.EqualFold(name, "User-Agent") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		for _, value := range header[name] {
			args = append(args, "--http-header", name+": "+value)
		}
	}
	args = append(append(args, l.Args...), target)

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, l.Path, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.Env = withoutTelemetry(os.Environ())
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("render %s: %w", target, ctx.Err())
		}
		return nil, fmt.Errorf("render %s: %w: %s", target, err, lastLine(stderr.String()))
	}
	if stdout.Len() == 0 {
		return nil, fmt.Errorf("render %s: lightpanda returned no html", target)
	}
	return stdout.Bytes(), nil
}

// withoutTelemetry sets the variable that turns Lightpanda's telemetry off, unless
// the environment has it: Lightpanda only checks that it is set.
func withoutTelemetry(env []string) []string {
	const name = "LIGHTPANDA_DISABLE_TELEMETRY"
	if slices.ContainsFunc(env, func(e string) bool { return strings.HasPrefix(e, name+"=") }) {
		return env
	}
	return append(env, name+"=true")
}

package render

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const (
	// maxHTML is the most html a browser may return for a page
	maxHTML = 64 << 20
	// maxLog is the most a browser may write to stderr
	maxLog = 16 << 20
	// waitDelay is how long a browser's helper processes may keep its pipes
	// open once it has exited or was stopped
	waitDelay = 5 * time.Second
)

// capture keeps what a process writes up to limit bytes and drops the rest, so
// the process never blocks on a full pipe
type capture struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (c *capture) Write(p []byte) (int, error) {
	if room := c.limit - c.buf.Len(); len(p) > room {
		c.truncated = true
		c.buf.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return c.buf.Write(p)
}

// output is what a browser wrote: the page on stdout, its log on stderr
type output struct {
	html []byte
	log  string
	// logCut is set if the log was longer than maxLog
	logCut bool
}

// execute runs a browser and returns what it wrote; nil env is the environment
// of this process. More html than maxHTML is an error, half a page would be
// judged as the whole.
func execute(ctx context.Context, target, path string, args, env []string) (output, error) {
	stdout, stderr := &capture{limit: maxHTML}, &capture{limit: maxLog}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdout, cmd.Stderr, cmd.Env = stdout, stderr, env
	cmd.WaitDelay = waitDelay
	// ErrWaitDelay is a browser that exited cleanly while a helper still held
	// its pipes: it has written its page
	if err := cmd.Run(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		if ctx.Err() != nil {
			return output{}, fmt.Errorf("render %s: %w", target, ctx.Err())
		}
		return output{}, fmt.Errorf("render %s: %w: %s", target, err, tailLines(stderr.buf.String()))
	}
	if stdout.truncated {
		return output{}, fmt.Errorf("render %s: the browser returned more than %d MiB of html", target, maxHTML>>20)
	}
	return output{html: stdout.buf.Bytes(), log: stderr.buf.String(), logCut: stderr.truncated}, nil
}

// tailLines is the end of what a process wrote to stderr: its last lines say
// why it failed, the very last one is often only a pointer to a verbose flag
func tailLines(s string) string {
	var lines []string
	for line := range strings.SplitSeq(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines[max(0, len(lines)-3):], " | ")
}

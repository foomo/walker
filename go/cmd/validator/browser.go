package main

import (
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/foomo/walker/go/internal/ci"
	"github.com/foomo/walker/go/internal/render"
)

// browserFlags name the browser of the rendered rules
type browserFlags struct {
	chrome, lightpanda   string
	args, lightpandaArgs []string
	wait                 time.Duration
	viewport             string
}

func (b *browserFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&b.chrome, "chrome", "", "Chrome or Chromium for the rendered rules: a path, a name on PATH or \"auto\" ($CHROME_BIN, then the usual places); without it those rules fail")
	fs.DurationVar(&b.wait, "render-wait", 0, "longest time a page gets to run its scripts in the browser, 0 is the browser's default (Chrome 10s, Lightpanda 5s)")
	fs.StringVar(&b.lightpanda, "lightpanda", "", "Lightpanda instead of Chrome for the rendered rules: a path, a name on PATH or \"auto\" ($LIGHTPANDA_BIN, then PATH); lighter and faster, but it implements only part of the web platform and refuses a user agent that contains Mozilla")
	fs.StringVar(&b.viewport, "render-viewport", "", "window size of the Chrome that renders pages for the rendered rules, WxH, eg 390x844; needs --chrome")
	fs.Func("lightpanda-arg", "extra Lightpanda flag, repeatable", func(s string) error {
		b.lightpandaArgs = append(b.lightpandaArgs, s)
		return nil
	})
	fs.Func("chrome-arg", "extra Chrome flag, repeatable, eg --no-sandbox in a container", func(s string) error {
		b.args = append(b.args, s)
		return nil
	})
}

// resolve returns the renderer, nil if no browser was asked for
func (b *browserFlags) resolve(insecure bool) (ci.Renderer, error) {
	chrome, lightpanda := strings.TrimSpace(b.chrome) != "", strings.TrimSpace(b.lightpanda) != ""
	var viewport render.Viewport
	if b.viewport != "" {
		if !chrome || lightpanda {
			return nil, errors.New("--render-viewport needs --chrome")
		}
		var err error
		if viewport, err = parseViewport(b.viewport); err != nil {
			return nil, err
		}
	}
	switch {
	case chrome && lightpanda:
		return nil, errors.New("--chrome and --lightpanda exclude each other")
	case lightpanda:
		l, err := render.NewLightpanda(b.lightpanda)
		if err != nil {
			return nil, err
		}
		l.Args, l.Insecure, l.Wait = b.lightpandaArgs, insecure, b.wait
		return l, nil
	case chrome:
		c, err := render.New(b.chrome)
		if err != nil {
			return nil, err
		}
		c.Args, c.Insecure, c.Budget, c.Viewport = b.args, insecure, b.wait, viewport
		return c, nil
	}
	return nil, nil
}

func parseViewport(s string) (render.Viewport, error) {
	w, h, ok := strings.Cut(strings.ToLower(s), "x")
	width, errW := strconv.Atoi(strings.TrimSpace(w))
	height, errH := strconv.Atoi(strings.TrimSpace(h))
	if !ok || errW != nil || errH != nil || width <= 0 || height <= 0 {
		return render.Viewport{}, fmt.Errorf("--render-viewport %q: want WxH, two positive numbers such as 390x844", s)
	}
	return render.Viewport{Width: width, Height: height}, nil
}

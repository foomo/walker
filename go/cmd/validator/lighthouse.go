package main

import (
	"flag"
	"time"

	"github.com/foomo/walker/go/internal/ci"
	"github.com/foomo/walker/go/internal/lighthouse"
	"github.com/foomo/walker/go/internal/render"
)

// lighthouseFlags name the Lighthouse of the web-vitals rules
type lighthouseFlags struct {
	path    string
	args    []string
	timeout time.Duration
}

func (l *lighthouseFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&l.path, "lighthouse", "", "Lighthouse CLI for the web-vitals rules: a path, a name on PATH or \"auto\" ($LIGHTHOUSE_BIN, then PATH); without it those rules fail. Audits run one at a time")
	fs.DurationVar(&l.timeout, "lighthouse-timeout", 0, "longest time one Lighthouse audit gets, 0 is 3 minutes")
	fs.Func("lighthouse-arg", "extra Lighthouse flag, repeatable", func(s string) error {
		l.args = append(l.args, s)
		return nil
	})
}

// resolve returns the auditor, nil if Lighthouse was not asked for. --chrome
// names the browser it drives and --chrome-arg goes to that browser's flags.
func (l *lighthouseFlags) resolve(browser *browserFlags, insecure bool) (ci.Auditor, error) {
	if l.path == "" {
		return nil, nil
	}
	lh, err := lighthouse.New(l.path)
	if err != nil {
		return nil, err
	}
	if browser.chrome != "" {
		if lh.Chrome, err = render.Find(browser.chrome); err != nil {
			return nil, err
		}
	}
	lh.ChromeFlags, lh.Args, lh.Timeout, lh.Insecure = browser.args, l.args, l.timeout, insecure
	return lh, nil
}

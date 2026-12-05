//go:build !windows

package lighthouse

import "os"

// terminate interrupts Lighthouse: chrome-launcher closes the Chrome it started
// on SIGINT only, a SIGTERM would leave it running.
func terminate(p *os.Process) error { return p.Signal(os.Interrupt) }

//go:build windows

package lighthouse

import "os"

func terminate(p *os.Process) error { return p.Kill() }

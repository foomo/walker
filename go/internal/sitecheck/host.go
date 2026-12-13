package sitecheck

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/foomo/walker/go/internal/vo"
)

var tlsVersions = map[string]uint16{
	"1.0": tls.VersionTLS10,
	"1.1": tls.VersionTLS11,
	"1.2": tls.VersionTLS12,
	"1.3": tls.VersionTLS13,
}

// HostProber runs the host rules - tls, certificate and the ALPN of a host
// scoped proto rule - against a host. The zero value works.
type HostProber struct {
	// Timeout is per connection, default 5s
	Timeout time.Duration
	// RootCAs verify certificates, nil is the system's
	RootCAs *x509.CertPool
	// Now is the time certificates are checked at, nil is time.Now
	Now func() time.Time
	// Dial replaces how the tcp connection is made, nil is a net.Dialer
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

type handshake struct {
	state tls.ConnectionState
	err   error
}

// dialError is a connection that could not be made, as opposed to a server
// that refused a handshake
type dialError struct{ err error }

func (e dialError) Error() string { return e.err.Error() }

func (e dialError) Unwrap() error { return e.err }

func (r *Rules) hostRules() []*Rule {
	var out []*Rule
	for rule := range r.rules() {
		if rule.hostScoped() {
			out = append(out, rule)
		}
	}
	return out
}

// HasHostRules reports whether Probe has anything to do.
func (r *Rules) HasHostRules() bool { return len(r.hostRules()) > 0 }

// Probe connects to host - a name, or name:port, default port 443 - and checks
// it against the active host rules. A finding's URL is host. A host that cannot
// be reached gets one finding per rule, never a claim that it refused something.
func (p HostProber) Probe(ctx context.Context, r *Rules, host string) []vo.CheckFinding {
	return p.Check(ctx, r, host).Findings
}

// Check is Probe that also says which rules ran: all active host rules, an
// unreachable host fails them.
func (p HostProber) Check(ctx context.Context, r *Rules, host string) Outcome {
	rules := r.hostRules()
	if len(rules) == 0 {
		return Outcome{}
	}
	addr, serverName := hostAddr(host)
	conn := &probeConn{p: p, addr: addr, serverName: serverName, versions: map[uint16]handshake{}}

	var out Outcome
	for _, rule := range rules {
		out.Ran = append(out.Ran, rule.ID)
		var findings []string
		switch rule.Type {
		case RuleTypeTLS:
			findings = conn.checkTLS(ctx, rule)
		case RuleTypeCertificate:
			findings = conn.checkCertificate(ctx, rule)
		case RuleTypeProto:
			findings = conn.checkALPN(ctx, rule)
		}
		for _, f := range findings {
			out.Findings = append(out.Findings, rule.finding(host, "%s", f))
		}
	}
	return out
}

func hostAddr(host string) (addr, serverName string) {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return host, h
	}
	return net.JoinHostPort(strings.Trim(host, "[]"), "443"), strings.Trim(host, "[]")
}

type probeConn struct {
	p          HostProber
	addr       string
	serverName string
	versions   map[uint16]handshake
	main       *handshake
}

func (c *probeConn) handshake(ctx context.Context, minVersion, maxVersion uint16) handshake {
	timeout := c.p.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	dial := c.p.Dial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	raw, err := dial(ctx, "tcp", c.addr)
	if err != nil {
		return handshake{err: dialError{err}}
	}
	defer func() { _ = raw.Close() }()
	conn := tls.Client(raw, &tls.Config{
		ServerName:         c.serverName,
		MinVersion:         minVersion,
		MaxVersion:         maxVersion,
		NextProtos:         []string{"h2", "http/1.1"},
		InsecureSkipVerify: true, // the certificate is verified by hand, the handshake may succeed without
	})
	if err := conn.HandshakeContext(ctx); err != nil {
		return handshake{err: err}
	}
	return handshake{state: conn.ConnectionState()}
}

func (c *probeConn) version(ctx context.Context, v uint16) handshake {
	if h, ok := c.versions[v]; ok {
		return h
	}
	h := c.handshake(ctx, v, v)
	c.versions[v] = h
	return h
}

// best is the handshake that offers everything the client speaks, the one the
// certificate and the ALPN are read from
func (c *probeConn) best(ctx context.Context) handshake {
	if c.main == nil {
		h := c.handshake(ctx, tls.VersionTLS12, tls.VersionTLS13)
		c.main = &h
	}
	return *c.main
}

func unreachable(h handshake, addr string) []string {
	if de, ok := errors.AsType[dialError](h.err); ok {
		return []string{fmt.Sprintf("cannot connect to %s: %v", addr, de.err)}
	}
	return nil
}

func (c *probeConn) checkTLS(ctx context.Context, rule *Rule) (findings []string) {
	for _, name := range rule.Accept {
		h := c.version(ctx, tlsVersions[name])
		if msg := unreachable(h, c.addr); msg != nil {
			return msg
		}
		if h.err != nil {
			findings = append(findings, fmt.Sprintf("TLS %s handshake failed: %v, want it accepted", name, h.err))
		}
	}
	for _, name := range rule.Refuse {
		h := c.version(ctx, tlsVersions[name])
		if msg := unreachable(h, c.addr); msg != nil {
			return msg
		}
		if h.err == nil {
			findings = append(findings, fmt.Sprintf("TLS %s is accepted, want it refused", name))
		}
	}
	return findings
}

func (c *probeConn) now() time.Time {
	if c.p.Now != nil {
		return c.p.Now()
	}
	return time.Now()
}

func (c *probeConn) checkCertificate(ctx context.Context, rule *Rule) (findings []string) {
	h := c.best(ctx)
	if msg := unreachable(h, c.addr); msg != nil {
		return msg
	}
	if h.err != nil {
		return []string{fmt.Sprintf("TLS handshake failed: %v", h.err)}
	}
	certs := h.state.PeerCertificates
	if len(certs) == 0 {
		return []string{"the server sent no certificate"}
	}
	leaf, now := certs[0], c.now()
	if rule.Verify {
		intermediates := x509.NewCertPool()
		for _, cert := range certs[1:] {
			intermediates.AddCert(cert)
		}
		_, err := leaf.Verify(x509.VerifyOptions{DNSName: c.serverName, Roots: c.p.RootCAs, Intermediates: intermediates, CurrentTime: now})
		if err != nil {
			findings = append(findings, fmt.Sprintf("certificate does not verify: %v", err))
		}
	}
	for _, name := range rule.Names {
		if err := leaf.VerifyHostname(name); err != nil {
			findings = append(findings, fmt.Sprintf("certificate does not cover %s: %v", name, err))
		}
	}
	if rule.MinDays > 0 {
		if days := int(leaf.NotAfter.Sub(now).Hours() / 24); days < rule.MinDays {
			findings = append(findings, fmt.Sprintf("certificate expires in %d days (%s), want at least %d", days, leaf.NotAfter.Format("2006-01-02"), rule.MinDays))
		}
	}
	return findings
}

func (c *probeConn) checkALPN(ctx context.Context, rule *Rule) []string {
	h := c.best(ctx)
	if msg := unreachable(h, c.addr); msg != nil {
		return msg
	}
	if h.err != nil {
		return []string{fmt.Sprintf("TLS handshake failed: %v", h.err)}
	}
	got := h.state.NegotiatedProtocol
	if slices.Contains(rule.Expect, got) {
		return nil
	}
	if got == "" {
		got = "no ALPN"
	} else {
		got = "ALPN " + got
	}
	return []string{fmt.Sprintf("%s, want %s", got, strings.Join(rule.Expect, " or "))}
}

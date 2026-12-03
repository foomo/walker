package sitecheck

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type authority struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	der  []byte
}

func (a *authority) pool() *x509.CertPool {
	p := x509.NewCertPool()
	p.AddCert(a.cert)
	return p
}

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	return k
}

func sign(t *testing.T, tmpl *x509.Certificate, parent *authority) (*x509.Certificate, *ecdsa.PrivateKey, []byte) {
	t.Helper()
	key := newKey(t)
	tmpl.SerialNumber = big.NewInt(time.Now().UnixNano())
	signerCert, signerKey := tmpl, key
	if parent != nil {
		signerCert, signerKey = parent.cert, parent.key
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, signerCert, &key.PublicKey, signerKey)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return cert, key, der
}

func newCA(t *testing.T, parent *authority) *authority {
	t.Helper()
	cert, key, der := sign(t, &x509.Certificate{
		Subject:               pkix.Name{CommonName: "test ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}, parent)
	return &authority{cert, key, der}
}

type leafOptions struct {
	names    []string
	notAfter time.Time
	// withChain sends these authorities' certificates after the leaf
	withChain []*authority
}

func issue(t *testing.T, ca *authority, o leafOptions) tls.Certificate {
	t.Helper()
	if o.notAfter.IsZero() {
		o.notAfter = time.Now().Add(90 * 24 * time.Hour)
	}
	tmpl := &x509.Certificate{
		Subject:     pkix.Name{CommonName: o.names[0]},
		DNSNames:    o.names,
		NotBefore:   time.Now().Add(-time.Hour),
		NotAfter:    o.notAfter,
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	_, key, der := sign(t, tmpl, ca)
	chain := [][]byte{der}
	for _, extra := range o.withChain {
		chain = append(chain, extra.der)
	}
	return tls.Certificate{Certificate: chain, PrivateKey: key}
}

// tlsServer answers handshakes and hangs up; it returns a prober that reaches it
// whatever host is asked for
func tlsServer(t *testing.T, cfg *tls.Config) (HostProber, *atomic.Int32) {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", cfg)
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_ = conn.(*tls.Conn).Handshake()
				conn.Close()
			}()
		}
	}()
	var dials atomic.Int32
	var d net.Dialer
	return HostProber{
		Timeout: 3 * time.Second,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			dials.Add(1)
			return d.DialContext(ctx, network, ln.Addr().String())
		},
	}, &dials
}

func probe(t *testing.T, p HostProber, rules, host string) (rulesIDs, messages []string) {
	t.Helper()
	r := mustLoad(t, rules)
	for _, f := range p.Probe(context.Background(), r, host) {
		rulesIDs = append(rulesIDs, f.Rule)
		messages = append(messages, f.Message)
		assert.Equal(t, host, f.URL, "a host finding is about the host")
	}
	return rulesIDs, messages
}

func TestProbeTLSVersions(t *testing.T) {
	ca := newCA(t, nil)
	cert := issue(t, ca, leafOptions{names: []string{"www.example.test"}})
	const rule = `
rules:
  - id: tls
    tags: [Req-03.1]
    type: tls
    accept: ["1.2", "1.3"]
    refuse: ["1.0", "1.1"]
`
	t.Run("modern server", func(t *testing.T) {
		p, _ := tlsServer(t, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
		ids, msgs := probe(t, p, rule, "www.example.test")
		assert.Empty(t, ids, msgs)
	})
	t.Run("server that still speaks 1.0 and 1.1", func(t *testing.T) {
		p, _ := tlsServer(t, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS10})
		ids, msgs := probe(t, p, rule, "www.example.test")
		assert.Equal(t, []string{"tls", "tls"}, ids)
		assert.ElementsMatch(t, []string{"TLS 1.0 is accepted, want it refused", "TLS 1.1 is accepted, want it refused"}, msgs)
	})
	t.Run("server without 1.3", func(t *testing.T) {
		p, _ := tlsServer(t, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS12})
		ids, msgs := probe(t, p, rule, "www.example.test")
		assert.Equal(t, []string{"tls"}, ids)
		assert.Contains(t, msgs[0], "TLS 1.3 handshake failed")
		assert.Contains(t, msgs[0], "want it accepted")
	})
}

func TestProbeCertificate(t *testing.T) {
	ca := newCA(t, nil)
	const rule = `
rules:
  - id: cert
    tags: [Req-03.3]
    type: certificate
    verify: true
    names: [www.example.test, example.test]
    min-days: 30
`
	good := func() tls.Certificate {
		return issue(t, ca, leafOptions{names: []string{"www.example.test", "example.test"}})
	}
	serve := func(c tls.Certificate) HostProber {
		p, _ := tlsServer(t, &tls.Config{Certificates: []tls.Certificate{c}})
		p.RootCAs = ca.pool()
		return p
	}

	t.Run("valid", func(t *testing.T) {
		ids, msgs := probe(t, serve(good()), rule, "www.example.test")
		assert.Empty(t, ids, msgs)
	})
	t.Run("unknown authority", func(t *testing.T) {
		p := serve(good())
		p.RootCAs = newCA(t, nil).pool()
		ids, msgs := probe(t, p, rule, "www.example.test")
		assert.Equal(t, []string{"cert"}, ids)
		assert.Contains(t, msgs[0], "certificate does not verify")
		assert.Contains(t, msgs[0], "unknown authority")
	})
	t.Run("expired", func(t *testing.T) {
		c := issue(t, ca, leafOptions{names: []string{"www.example.test", "example.test"}, notAfter: time.Now().Add(-time.Hour)})
		ids, msgs := probe(t, serve(c), rule, "www.example.test")
		assert.Equal(t, []string{"cert", "cert"}, ids, msgs)
		assert.Contains(t, msgs[0]+msgs[1], "expired")
	})
	t.Run("too little validity left", func(t *testing.T) {
		c := issue(t, ca, leafOptions{names: []string{"www.example.test", "example.test"}, notAfter: time.Now().Add(10*24*time.Hour + time.Hour)})
		ids, msgs := probe(t, serve(c), rule, "www.example.test")
		assert.Equal(t, []string{"cert"}, ids)
		assert.Contains(t, msgs[0], "expires in 10 days (")
		assert.Contains(t, msgs[0], "want at least 30")
	})
	t.Run("a name it does not cover", func(t *testing.T) {
		c := issue(t, ca, leafOptions{names: []string{"www.example.test"}})
		ids, msgs := probe(t, serve(c), rule, "www.example.test")
		assert.Equal(t, []string{"cert"}, ids)
		assert.Contains(t, msgs[0], "does not cover example.test")
	})
	t.Run("the host is not on the certificate", func(t *testing.T) {
		ids, msgs := probe(t, serve(good()), rule, "other.example.test")
		assert.Equal(t, []string{"cert"}, ids)
		assert.Contains(t, msgs[0], "certificate does not verify")
	})
	t.Run("missing intermediate", func(t *testing.T) {
		inter := newCA(t, ca)
		leaf := issue(t, inter, leafOptions{names: []string{"www.example.test", "example.test"}})
		ids, msgs := probe(t, serve(leaf), rule, "www.example.test")
		assert.Equal(t, []string{"cert"}, ids)
		assert.Contains(t, msgs[0], "unknown authority")

		complete := issue(t, inter, leafOptions{names: []string{"www.example.test", "example.test"}, withChain: []*authority{inter}})
		ids, msgs = probe(t, serve(complete), rule, "www.example.test")
		assert.Empty(t, ids, msgs)
	})
}

func TestProbeALPN(t *testing.T) {
	ca := newCA(t, nil)
	cert := issue(t, ca, leafOptions{names: []string{"www.example.test"}})
	const rule = "rules:\n  - id: h2\n    tags: [Req-02.2]\n    type: proto\n    scope: host\n    expect: h2\n"

	h2, _ := tlsServer(t, &tls.Config{Certificates: []tls.Certificate{cert}, NextProtos: []string{"h2", "http/1.1"}})
	ids, msgs := probe(t, h2, rule, "www.example.test")
	assert.Empty(t, ids, msgs)

	h1, _ := tlsServer(t, &tls.Config{Certificates: []tls.Certificate{cert}, NextProtos: []string{"http/1.1"}})
	ids, msgs = probe(t, h1, rule, "www.example.test")
	assert.Equal(t, []string{"h2"}, ids)
	assert.Equal(t, "ALPN http/1.1, want h2", msgs[0])

	none, _ := tlsServer(t, &tls.Config{Certificates: []tls.Certificate{cert}})
	_, msgs = probe(t, none, rule, "www.example.test")
	assert.Equal(t, "no ALPN, want h2", msgs[0])
}

func TestProbeHostThatCannotBeReached(t *testing.T) {
	p := HostProber{Dial: func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("no route") }}
	ids, msgs := probe(t, p, `
rules:
  - id: tls
    type: tls
    accept: ["1.2"]
    refuse: ["1.0"]
  - id: cert
    type: certificate
    verify: true
`, "www.example.test")
	assert.Equal(t, []string{"tls", "cert"}, ids, "every rule says so, none claims the host refused anything")
	for _, m := range msgs {
		assert.Contains(t, m, "cannot connect to www.example.test:443: no route")
	}
}

func TestProbeOnlyDialsForTheRulesThatNeedIt(t *testing.T) {
	ca := newCA(t, nil)
	p, dials := tlsServer(t, &tls.Config{Certificates: []tls.Certificate{issue(t, ca, leafOptions{names: []string{"a.test"}})}})

	probe(t, p, "rules:\n  - id: s\n    type: status\n    expect: 200\n", "a.test")
	assert.Zero(t, dials.Load(), "no host rule, no connection")

	probe(t, p, "decisions: {on: false}\nrules:\n  - id: tls\n    type: tls\n    accept: ['1.2']\n    enabled-if: on\n", "a.test")
	assert.Zero(t, dials.Load(), "a rule a decision switched off")

	probe(t, p, "rules:\n  - id: tls\n    type: tls\n    accept: ['1.2', '1.3']\n", "a.test")
	assert.EqualValues(t, 2, dials.Load(), "one handshake per version")

	dials.Store(0)
	probe(t, p, "rules:\n  - id: c\n    type: certificate\n    verify: true\n    min-days: 1\n  - id: h2\n    type: proto\n    scope: host\n    expect: h2\n", "a.test")
	assert.EqualValues(t, 1, dials.Load(), "certificate and ALPN share one handshake")
}

func TestProbeHostWithAPort(t *testing.T) {
	var gotAddr string
	p := HostProber{Dial: func(_ context.Context, _, addr string) (net.Conn, error) {
		gotAddr = addr
		return nil, errors.New("stop")
	}}
	probe(t, p, "rules:\n  - id: tls\n    type: tls\n    accept: ['1.2']\n", "www.example.test:8443")
	assert.Equal(t, "www.example.test:8443", gotAddr)
	probe(t, p, "rules:\n  - id: tls\n    type: tls\n    accept: ['1.2']\n", "www.example.test")
	assert.Equal(t, "www.example.test:443", gotAddr)
}

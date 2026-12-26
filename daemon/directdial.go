package main

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync/atomic"

	"github.com/ehsan/em-wall/core/proxy"
)

// The direct upstream: a pseudo proxy name that dials from this machine
// itself.
//
// Traffic that reaches the netstack normally leaves through a proxy. A bot
// check has to leave the way the site it guards did (challengewatch.go),
// and that can be the machine's own connection. "_direct" in an entry's
// ProxyNames means that; "_direct:utun3" means out one interface, for a site
// whose rule names one. Never stored, never offered in the UI, and refused
// as a proxy name.
const directUpstream = "_direct"

func isDirectUpstream(name string) bool {
	return name == directUpstream || strings.HasPrefix(name, directUpstream+":")
}

// directUpstreamFor names the direct upstream leaving by iface ("" = the
// default route).
func directUpstreamFor(iface string) string {
	if iface == "" {
		return directUpstream
	}
	return directUpstream + ":" + iface
}

// dialThrough returns a dialer through a proxy-store entry (an xray entry's
// hidden row, or a plain proxy) or the direct upstream.
func (d *handlerDeps) dialThrough(ctx context.Context, name string) (dialContext, error) {
	if isDirectUpstream(name) {
		return d.dialDirect(name)
	}
	if d.proxyStore == nil || name == "" {
		return nil, errors.New("no upstream")
	}
	p, err := d.proxyStore.GetByName(ctx, name)
	if err != nil {
		return nil, err
	}
	dl, err := proxy.NewDialer(p)
	if err != nil {
		return nil, err
	}
	return proxyDialContext(dl), nil
}

// dialDirect dials like an app on this machine would, IPv6 first with a
// quick fallback to IPv4 (so the far side sees the address a browser shows
// it), but resolves names at em-wall's own upstream resolvers: the system
// resolver is em-wall, which would answer with a FakeIP and loop back here.
func (d *handlerDeps) dialDirect(name string) (dialContext, error) {
	dl := &net.Dialer{}
	if _, iface, ok := strings.Cut(name, ":"); ok {
		ifc, err := net.InterfaceByName(iface)
		if err != nil {
			return nil, err
		}
		dl = boundDialer(ifc.Index)
	}
	d.mu.Lock()
	servers := splitCSV(d.upstream)
	d.mu.Unlock()
	if len(servers) == 0 {
		servers = publicFallbackDNS
	}
	var turn atomic.Uint32
	dl.Resolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		// The Go resolver retries; give each try the next server.
		s := servers[int(turn.Add(1)-1)%len(servers)]
		return (&net.Dialer{}).DialContext(ctx, network, s)
	}}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if net.ParseIP(host) == nil && !strings.HasSuffix(host, ".") {
			host += "." // no search domains
		}
		return dl.DialContext(ctx, network, net.JoinHostPort(host, port))
	}, nil
}

// udpRelay is one UDP path to a destination: a SOCKS5 association, or a
// plain socket for the direct upstream. One reader and one writer at a time.
type udpRelay struct {
	send  func(payload []byte, host string, port int) error
	recv  func(b []byte) (int, error)
	close func() error
	// waitClosed returns when the far side drops the path, or on close.
	waitClosed func()
}

func socksRelay(s *proxy.UDPSession) *udpRelay {
	return &udpRelay{send: s.WriteTo, recv: s.Read, close: s.Close, waitClosed: func() {
		_, _ = s.CtrlConn().Read(make([]byte, 1))
	}}
}

// directRelay sends every datagram to the address c is connected to.
func directRelay(c net.Conn) *udpRelay {
	done := make(chan struct{})
	var closed atomic.Bool
	return &udpRelay{
		send: func(b []byte, _ string, _ int) error { _, err := c.Write(b); return err },
		recv: c.Read,
		close: func() error {
			if closed.CompareAndSwap(false, true) {
				close(done)
			}
			return c.Close()
		},
		waitClosed: func() { <-done },
	}
}

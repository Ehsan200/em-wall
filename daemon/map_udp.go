package main

import (
	"bufio"
	"bytes"
	"context"
	"math"
	"net/netip"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Where a direct call goes.
//
// A browser's QUIC socket is connected, so the system's socket table names
// its remote end like a TCP connection's. A call's isn't: WebRTC, Teams,
// Zoom and the like send from one unconnected socket, which the table lists
// with its bytes and "*:*". The routing table has the other half: the kernel
// keeps an entry per remote address, with its own byte counters. A call moves
// a steady, two-way stream, so the address whose counters grow like the
// socket's is where that socket's media goes.
//
// It is a match by rate, not a fact read from the system, so it is made only
// for a socket that carries real traffic, against addresses no connected
// socket accounts for. The routing table is read only while there is such a
// socket, and in the background: a read takes a second.

const (
	// udpWindow is how far back rates look.
	udpWindow  = 10 * time.Second
	udpMinSpan = 900 * time.Millisecond
	// A socket carries media past these rates (bytes/s): the busier way, and
	// the quieter one — a muted call still sends reports.
	udpBusy  = 2000
	udpQuiet = 200
	// The route counts IP and UDP headers too (28 bytes a packet), which
	// matters for small audio packets, and the two rates are taken over
	// slightly different moments.
	udpRatioMin = 0.6
	udpRatioMax = 2.5
	// udpTries: reads of the routing table without a match before the socket
	// is shown with an unknown destination.
	udpTries = 3
	// udpSettled is how old the last read may get while every busy socket
	// has its address.
	udpSettled = 4 * time.Second
)

// udpPlacer matches unconnected UDP sockets to addresses across polls. place
// is called by one poll at a time.
type udpPlacer struct {
	read  func(ctx context.Context) ([]byte, error) // nettop; tests replace it
	spawn func(func())                              // go; tests run it in place
	now   func() time.Time

	socks []udpSnap[string]     // within udpWindow, oldest first
	at    map[string]netip.Addr // socket → matched address
	since map[string]int        // busy socket → reads when it was first seen busy

	mu      sync.Mutex // guards the rest
	routes  []udpSnap[netip.Addr]
	reads   int
	reading bool
}

// udpSnap is the counters at one moment.
type udpSnap[K comparable] struct {
	at time.Time
	n  map[K]flowBytes
}

func newUDPPlacer() *udpPlacer {
	return &udpPlacer{read: runNettopRoutes, spawn: func(f func()) { go f() }, now: time.Now,
		at: map[string]netip.Addr{}, since: map[string]int{}}
}

// runNettopRoutes takes two samples a second apart: nettop often prints the
// first before the kernel has handed it every route.
func runNettopRoutes(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, directSampleTimeout)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/bin/nettop", "-m", "route", "-L", "2", "-s", "1", "-n", "-x",
		"-J", "bytes_in,bytes_out").Output()
}

// parseNettopRoutes reads `nettop -m route` CSV, one map per sample (each
// starts with a header): "1.2.3.4,in,out," per remote address, among routes
// to networks and interfaces ("… -> utun8 -> …").
func parseNettopRoutes(b []byte) []map[netip.Addr]flowBytes {
	var out []map[netip.Addr]flowBytes
	in, sent := -1, -1
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Split(strings.TrimSpace(sc.Text()), ",")
		if len(f) < 2 {
			continue
		}
		if f[0] == "" {
			for i, name := range f {
				switch name {
				case "bytes_in":
					in = i
				case "bytes_out":
					sent = i
				}
			}
			out = append(out, map[netip.Addr]flowBytes{})
			continue
		}
		if len(out) == 0 || in < 0 || sent < 0 || in >= len(f) || sent >= len(f) {
			continue
		}
		host, _, _ := strings.Cut(f[0], "%")
		a, err := netip.ParseAddr(host)
		if err != nil || !publicRemote(a.Unmap()) {
			continue
		}
		down, err1 := strconv.ParseInt(f[in], 10, 64)
		up, err2 := strconv.ParseInt(f[sent], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		m := out[len(out)-1]
		have := m[a.Unmap()] // one address can have a route per interface
		m[a.Unmap()] = flowBytes{have.up + up, have.down + down}
	}
	return out
}

// place returns conns with each unconnected socket either given the address
// it talks to and its rates, or left out: idle, or not settled yet. One that
// stays unmatched is kept without an address.
func (p *udpPlacer) place(now time.Time, conns []directConn) []directConn {
	cur := map[string]flowBytes{}
	taken := map[netip.Addr]bool{} // a connected socket accounts for these
	for _, c := range conns {
		if c.open {
			cur[c.key] = flowBytes{c.out, c.in}
		} else {
			taken[c.remote] = true
		}
	}
	p.socks = append(within(p.socks, now), udpSnap[string]{now, cur})

	p.mu.Lock()
	p.routes = within(p.routes, now)
	routes, reads := p.routes, p.reads
	p.mu.Unlock()

	busy := map[string][2]float64{} // socket → up, down
	for k := range cur {
		up, down, ok := rateOver(p.socks, k)
		if !ok || max(up, down) < udpBusy || min(up, down) < udpQuiet {
			continue
		}
		busy[k] = [2]float64{up, down}
		if _, seen := p.since[k]; !seen {
			p.since[k] = reads
		}
	}
	for k := range p.since {
		if _, ok := busy[k]; !ok {
			delete(p.since, k)
			delete(p.at, k)
		}
	}

	moving := map[netip.Addr][2]float64{}
	if len(busy) > 0 && len(routes) > 0 {
		for a := range routes[len(routes)-1].n {
			if taken[a] {
				continue
			}
			if up, down, ok := rateOver(routes, a); ok && up > 0 && down > 0 {
				moving[a] = [2]float64{up, down}
			}
		}
	}
	settled := true
	out := make([]directConn, 0, len(conns))
	for _, c := range conns {
		if !c.open {
			out = append(out, c)
			continue
		}
		r, ok := busy[c.key]
		if !ok {
			continue
		}
		if a, ok := closest(r, moving, p.at[c.key]); ok {
			p.at[c.key] = a
		}
		c.remote = p.at[c.key]
		if !c.remote.IsValid() {
			settled = false
			if reads-p.since[c.key] < udpTries {
				continue
			}
		}
		c.rateOut, c.rateIn = r[0], r[1]
		out = append(out, c)
	}
	if len(busy) > 0 && (!settled || len(routes) == 0 || now.Sub(routes[len(routes)-1].at) >= udpSettled) {
		p.refresh()
	}
	return out
}

// refresh reads the routing table unless a read is already on its way.
func (p *udpPlacer) refresh() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.reading {
		return
	}
	p.reading = true
	p.spawn(func() {
		b, _ := p.read(context.Background()) // what was printed before an error still counts
		samples, end := parseNettopRoutes(b), p.now()
		p.mu.Lock()
		defer p.mu.Unlock()
		p.reading = false
		p.reads++
		for i, m := range samples {
			p.routes = append(p.routes, udpSnap[netip.Addr]{end.Add(-time.Duration(len(samples)-1-i) * time.Second), m})
		}
	})
}

// within drops the snapshots older than udpWindow.
func within[K comparable](list []udpSnap[K], now time.Time) []udpSnap[K] {
	var out []udpSnap[K]
	for _, s := range list {
		if now.Sub(s.at) <= udpWindow {
			out = append(out, s)
		}
	}
	return out
}

// rateOver is k's bytes/s between the newest snapshot, which must have it,
// and the oldest that does.
func rateOver[K comparable](list []udpSnap[K], k K) (up, down float64, ok bool) {
	last := list[len(list)-1]
	b, ok := last.n[k]
	if !ok {
		return 0, 0, false
	}
	for _, s := range list {
		was, seen := s.n[k]
		dt := last.at.Sub(s.at)
		if dt < udpMinSpan {
			break
		}
		if seen {
			return float64(b.up-was.up) / dt.Seconds(), float64(b.down-was.down) / dt.Seconds(), true
		}
	}
	return 0, 0, false
}

// closest finds the address moving bytes like a socket does. The one it
// already has wins while it still fits, so two similar streams don't trade
// places.
func closest(sock [2]float64, moving map[netip.Addr][2]float64, have netip.Addr) (netip.Addr, bool) {
	var best netip.Addr
	least := math.Inf(1)
	for a, r := range moving {
		up, down := r[0]/sock[0], r[1]/sock[1]
		if min(up, down) < udpRatioMin || max(up, down) > udpRatioMax {
			continue
		}
		if a == have {
			return a, true
		}
		if off := math.Abs(math.Log(up)) + math.Abs(math.Log(down)); off < least || (off == least && a.Less(best)) {
			best, least = a, off
		}
	}
	return best, best.IsValid()
}

// callAddr names the call service whose media address a is, "" for none.
func callAddr(a netip.Addr) string {
	for _, s := range callServices {
		for _, r := range s.ranges {
			if r.Contains(a) {
				return s.key
			}
		}
	}
	return ""
}

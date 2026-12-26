package main

import (
	"net/netip"
	"sync"
	"time"

	"github.com/ehsan/em-wall/core/dnsproxy"
)

// dnsAnswers remembers which name each address was last handed out for, so
// the direct map (map_direct.go) can name a socket it only sees as an
// address and credit it to a group. Fed by dnsproxy's AnswerSink on every
// forwarded answer; FakeIP answers never reach it (those flows are named
// by liveConns already).
//
// While em-wall is off no query reaches the daemon, so only answers seen
// before switching off are known — apps keep connections and cached
// addresses for hours, which is why entries live answerKeep, far past any
// record TTL. In blocks-only every lookup still comes through here.
//
// Observation only: nothing routes on it.

const (
	answerKeep = 6 * time.Hour
	answerCap  = 50000
)

var dnsAnswers = newAnswerCache()

// answerTee hands every forwarded answer to each of its sinks, in order.
type answerTee []dnsproxy.AnswerSink

func (t answerTee) Answer(name string, ips []netip.Addr) {
	for _, s := range t {
		s.Answer(name, ips)
	}
}

type answerEntry struct {
	name string
	at   time.Time
}

type answerCache struct {
	now func() time.Time
	mu  sync.Mutex
	m   map[netip.Addr]answerEntry
}

func newAnswerCache() *answerCache {
	return &answerCache{now: time.Now, m: map[netip.Addr]answerEntry{}}
}

// Answer implements dnsproxy.AnswerSink. On the DNS path: one lock, no I/O.
func (c *answerCache) Answer(name string, ips []netip.Addr) {
	if c == nil || name == "" {
		return
	}
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.m)+len(ips) > answerCap {
		c.pruneLocked(now)
	}
	for _, ip := range ips {
		if len(c.m) >= answerCap {
			break
		}
		c.m[ip] = answerEntry{name: name, at: now}
	}
}

// pruneLocked drops expired entries; when that frees too little, it drops
// the older half so the cache keeps taking new answers.
func (c *answerCache) pruneLocked(now time.Time) {
	for ip, e := range c.m {
		if now.Sub(e.at) >= answerKeep {
			delete(c.m, ip)
		}
	}
	if len(c.m) < answerCap*9/10 {
		return
	}
	var sum time.Duration
	for _, e := range c.m {
		sum += now.Sub(e.at)
	}
	avg := sum / time.Duration(len(c.m))
	for ip, e := range c.m {
		if now.Sub(e.at) >= avg {
			delete(c.m, ip)
		}
	}
}

// name returns the name ip was last answered for, "" when unknown.
func (c *answerCache) name(ip netip.Addr) string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[ip]
	if !ok || c.now().Sub(e.at) >= answerKeep {
		return ""
	}
	return e.name
}

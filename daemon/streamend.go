package main

import (
	"errors"
	"net"
	"time"

	"github.com/ehsan/em-wall/core/proxy"
)

// How proxied TCP streams end.
//
// One byte back counts a connection as carried, so a response cut half-way
// looks exactly like a finished one: an app reports "connection lost" while
// the health numbers stay clean. This labels each finished splice and counts
// the suspicious ends per upstream. It is observation only — nothing here
// feeds ranking, stickiness or the breaker.
//
// The label rests on TLS: a server that is done sends a close_notify alert
// as its last record, and a path that breaks can't forge one. Some servers
// skip it, hence "suspected", and hence no penalty.

const (
	endClient    = "client-closed"   // the app closed it
	endUpstream  = "upstream-closed" // the far side closed it, nothing suspicious
	endCut       = "cut"             // the far side broke off while in use
	endStalled   = "stalled"         // the app gave up waiting for a reply
	endIdleLimit = "idle-limit"      // both directions quiet for proxy.SpliceTimeout
	endEmWall    = "em-wall"         // closed by us (stale path, power switch)

	// streamStallMin is how long the client's bytes must have gone
	// unanswered when it hangs up for that to read as giving up.
	streamStallMin = 10 * time.Second

	// streamCutIdle: an upstream close after this much quiet is a server
	// dropping an idle keep-alive connection, not a cut.
	streamCutIdle = time.Minute

	// streamLogMin keeps ordinary ends of short connections out of the log.
	streamLogMin = 10 * time.Second
)

// streamTail keeps what classifying an end needs from the downstream.
type streamTail struct {
	tls  bool      // the first byte back opened a TLS record
	any  bool      // at least one byte came back
	last time.Time // when the latest bytes came
	n    int
	buf  [64]byte // the latest n bytes; longer than any alert record
}

func (s *streamTail) add(p []byte) {
	if len(p) == 0 {
		return
	}
	if !s.any {
		s.any = true
		s.tls = p[0] == 0x16 || p[0] == 0x15
	}
	s.last = time.Now()
	if len(p) >= len(s.buf) {
		s.n = copy(s.buf[:], p[len(p)-len(s.buf):])
		return
	}
	keep := min(s.n, len(s.buf)-len(p))
	copy(s.buf[:], s.buf[s.n-keep:s.n])
	s.n = keep + copy(s.buf[keep:], p)
}

// saidGoodbye reports whether the bytes end in a TLS alert record. TLS 1.3
// disguises alerts as application data, but theirs has a fixed size: 2 bytes
// of alert, 1 of type and a 16-byte tag.
func (s *streamTail) saidGoodbye() bool {
	b := s.buf[:s.n]
	if n := len(b); n >= 24 {
		if r := b[n-24:]; r[0] == 0x17 && r[1] == 0x03 && r[3] == 0 && r[4] == 19 {
			return true
		}
	}
	for i := 0; i+5 < len(b); i++ { // TLS 1.2: the alert type is in the clear
		if b[i] == 0x15 && b[i+1] == 0x03 && b[i+3] == 0 && int(b[i+4]) == len(b)-i-5 {
			return true
		}
	}
	return false
}

// streamEnd is what classifyEnd judges.
type streamEnd struct {
	byClient   bool
	err        error // nil = clean EOF
	byUs       bool
	tail       *streamTail
	quiet      time.Duration // since the last byte from the upstream
	unanswered time.Duration // how long the client's oldest unanswered bytes waited
}

func classifyEnd(e streamEnd) string {
	var ne net.Error
	switch {
	case e.byUs:
		return endEmWall
	case errors.As(e.err, &ne) && ne.Timeout():
		return endIdleLimit
	case e.byClient && e.unanswered >= streamStallMin:
		return endStalled
	case e.byClient:
		return endClient
	case e.tail.saidGoodbye() || e.quiet >= streamCutIdle:
		return endUpstream
	case e.err != nil || e.tail.tls:
		return endCut
	default:
		// Plain-text protocols end a reply by closing; nothing to tell a
		// finished one from a broken one.
		return endUpstream
	}
}

// noteStreamEnd labels a finished splice that carried data back (one that
// didn't is the no-data case, handled by the caller), counts it and logs it.
func (pf *proxyForwarder) noteStreamEnd(host string, port int, name string, up net.Conn, res proxy.SpliceResult, start time.Time) {
	t, ok := up.(*trackedConn)
	if !ok || !t.tail.any {
		return
	}
	// Judge at the moment the first side ended: the other can linger.
	at := start.Add(res.FirstEnd)
	quiet := max(0, at.Sub(t.tail.last))
	unanswered := t.stalledFor(at)
	end := classifyEnd(streamEnd{
		byClient: res.EndedByA, err: res.FirstErr, byUs: t.closed.Load(),
		tail: &t.tail, quiet: quiet, unanswered: unanswered,
	})
	pf.stats.streamEnded(name, end)

	if (end == endClient || end == endUpstream) && res.FirstEnd < streamLogMin {
		return
	}
	if ok, n := pf.sampler.allow("end|" + end + "|" + host + "|" + name); ok {
		how := "clean close"
		if res.FirstErr != nil {
			how = res.FirstErr.Error()
		}
		pf.logger.Printf("proxytun: stream %s:%d via %q ended: %s (%s) after %s — sent %s, recv %s, last reply %s earlier, unanswered %s (+%d more suppressed)",
			host, port, name, end, how, res.FirstEnd.Round(time.Millisecond), humanBytes(res.AtoB), humanBytes(res.BtoA),
			quiet.Round(time.Millisecond), unanswered.Round(time.Millisecond), n)
	}
}

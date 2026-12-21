package main

import (
	"net"
	"sort"
	"sync"
	"time"

	"github.com/ehsan/em-wall/core/groups"
	"github.com/ehsan/em-wall/core/ipc"
)

// Google Meet media outside the google-meet group.
//
// google-meet is a fixed list: Google documents Meet's media ranges on a help
// page and publishes no feed for them. Applied as direct, it takes the call's
// media off the proxy. If Google ever moves Meet media to a new range, that
// media lands back in the routed Google ranges and the call goes slow again
// with nothing to say why. meetWatch is the something: a raw-IP flow (no DNS
// name, so the address came out of the call's SDP) to a Google address on a
// Meet media port, outside the published ranges, is recorded per /24 and
// shown on the Health tab, so the fix (add the range) is visible.
//
// It only sees flows that reach the proxy utun, which is exactly the case
// that matters: media outside the list that already leaves direct needs no
// action.

const (
	meetStrayRetention = 24 * time.Hour
	meetStrayMax       = 64 // distinct /24s kept; the oldest goes first
	meetStrayLogEvery  = time.Hour
)

type meetStray struct {
	prefix   string // the /24 the address is in
	ip       string // last address seen in it
	port     int
	flows    int
	lastSeen time.Time
	loggedAt time.Time
}

type meetWatch struct {
	mu     sync.Mutex
	seen   map[string]*meetStray
	ranges []*net.IPNet
	now    func() time.Time
	logf   func(string, ...any)
}

func newMeetWatch(logf func(string, ...any)) *meetWatch {
	w := &meetWatch{seen: map[string]*meetStray{}, now: time.Now, logf: logf}
	for _, p := range groups.GoogleMeetMediaRanges {
		if _, n, err := net.ParseCIDR(p); err == nil {
			w.ranges = append(w.ranges, n)
		}
	}
	return w
}

// observe records a flow that an IP/CIDR rule sent through the proxy. Safe
// on a nil receiver.
func (w *meetWatch) observe(ip net.IP, port int) {
	if w == nil || !groups.GoogleMeetMediaPort(port) {
		return
	}
	v4 := ip.To4()
	if v4 == nil {
		return
	}
	for _, n := range w.ranges {
		if n.Contains(v4) {
			return // inside the published list
		}
	}
	// Google addresses only: 3478 is every STUN/TURN server's port.
	if gk, _, _ := groups.GroupForKey(v4.String()); gk != "google-media" {
		return
	}
	prefix := (&net.IPNet{IP: v4.Mask(net.CIDRMask(24, 32)), Mask: net.CIDRMask(24, 32)}).String()

	w.mu.Lock()
	now := w.now()
	w.pruneLocked(now)
	s, ok := w.seen[prefix]
	if !ok {
		s = &meetStray{prefix: prefix}
		w.seen[prefix] = s
	}
	s.ip, s.port, s.lastSeen = v4.String(), port, now
	s.flows++
	shouldLog := now.Sub(s.loggedAt) >= meetStrayLogEvery
	if shouldLog {
		s.loggedAt = now
	}
	w.mu.Unlock()

	if shouldLog && w.logf != nil {
		w.logf("meet-watch: Google Meet media to %s:%d is outside the google-meet group (range %s), so it goes through the proxy; if calls are slow, add %s to your direct rules", v4, port, prefix, prefix)
	}
}

// pruneLocked drops records past retention, then the oldest over the cap.
func (w *meetWatch) pruneLocked(now time.Time) {
	for k, s := range w.seen {
		if now.Sub(s.lastSeen) > meetStrayRetention {
			delete(w.seen, k)
		}
	}
	for len(w.seen) >= meetStrayMax {
		var oldest string
		for k, s := range w.seen {
			if oldest == "" || s.lastSeen.Before(w.seen[oldest].lastSeen) {
				oldest = k
			}
		}
		delete(w.seen, oldest)
	}
}

// snapshot lists the /24s seen within retention, most recent first. Never
// nil, so the DTO encodes an empty list rather than null.
func (w *meetWatch) snapshot() []ipc.MeetStrayDTO {
	out := []ipc.MeetStrayDTO{}
	if w == nil {
		return out
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	var live []*meetStray
	for _, s := range w.seen {
		if now.Sub(s.lastSeen) <= meetStrayRetention {
			live = append(live, s)
		}
	}
	sort.Slice(live, func(i, j int) bool { return live[i].lastSeen.After(live[j].lastSeen) })
	for _, s := range live {
		out = append(out, ipc.MeetStrayDTO{
			Prefix:   s.prefix,
			IP:       s.ip,
			Port:     s.port,
			Flows:    s.flows,
			LastSeen: s.lastSeen.Format(time.RFC3339),
		})
	}
	return out
}

package main

import (
	"net"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/ehsan/em-wall/core/groups"
	"github.com/ehsan/em-wall/core/ipc"
	"github.com/ehsan/em-wall/core/rules"
)

// Call media on the proxy: whether a call is on it, and media that should
// have left direct.
//
// callWatch sees the flows that reach the proxy utun. It counts the open
// ones per service, so a call switch (calls.go) can wait for a call to end
// before moving its media. And while a service's media is meant to go
// direct, whatever still arrives here is recorded per destination and shown
// on the Health tab: the call lags again, and nothing else would say why.
//
//   - meet: a raw-IP flow (no DNS name, so the address came out of the
//     call's SDP) to a Google address on a Meet media port. Google publishes
//     Meet's ranges on a help page, not as a feed, so a moved range shows up
//     this way.
//   - teams: a flow to a Teams media relay by name, or to a raw address in
//     Microsoft's Teams media ranges.

const (
	callStrayRetention = 24 * time.Hour
	callStrayMax       = 64 // distinct destinations kept; the oldest goes first
	callStrayLogEvery  = time.Hour
	// Just after media moves to the direct way, apps still use answers and
	// connections from before.
	callStrayGrace = 5 * time.Minute
)

const (
	callServiceMeet  = "meet"
	callServiceTeams = "teams"
)

type callStray struct {
	service  string
	dest     string // a /24, or a Teams relay name
	addr     string // last destination seen, host:port
	flows    int
	lastSeen time.Time
	loggedAt time.Time
}

type callWatch struct {
	mu    sync.Mutex
	seen  map[string]*callStray // service + "|" + dest
	meet  []*net.IPNet
	teams []*net.IPNet
	open  map[string]int // media flows open now, by service
	// directSince says since when a service's media goes direct
	// (callDirect.directSince); nil = never.
	directSince func(service string) (time.Time, bool)
	now         func() time.Time
	logf        func(string, ...any)
}

func newCallWatch(logf func(string, ...any)) *callWatch {
	return &callWatch{
		seen:  map[string]*callStray{},
		open:  map[string]int{},
		meet:  parseNets(groups.GoogleMeetMediaRanges),
		teams: parseNets(groups.TeamsMediaRanges),
		now:   time.Now,
		logf:  logf,
	}
}

func parseNets(cidrs []string) []*net.IPNet {
	var out []*net.IPNet
	for _, p := range cidrs {
		if _, n, err := net.ParseCIDR(p); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func inNets(nets []*net.IPNet, ip net.IP) bool {
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// begin notes a flow that a rule sent through the proxy and returns the func
// to call when it ends. host is the DNS name the flow was mapped from; "" or
// the bare address for a flow an IP/CIDR rule sent. Safe on a nil receiver.
func (w *callWatch) begin(ip net.IP, host string, port int) (end func()) {
	if w == nil {
		return func() {}
	}
	service, dest, addr, media := w.classify(ip, host, port)
	if service == "" {
		return func() {}
	}
	w.record(service, dest, addr)
	if !media {
		return func() {}
	}
	w.mu.Lock()
	w.open[service]++
	w.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			w.mu.Lock()
			w.open[service]--
			w.mu.Unlock()
		})
	}
}

// callAt names the service whose call a flow carries, "" when it isn't a
// call's media. Arguments as for begin.
func (w *callWatch) callAt(ip net.IP, host string, port int) string {
	if w == nil {
		return ""
	}
	if service, _, _, media := w.classify(ip, host, port); media {
		return service
	}
	return ""
}

// inCall reports whether service has media open through the proxy.
func (w *callWatch) inCall(service string) bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.open[service] > 0
}

// record keeps a flow that should have left direct.
func (w *callWatch) record(service, dest, addr string) {
	if w.directSince == nil {
		return
	}
	since, direct := w.directSince(service)
	w.mu.Lock()
	now := w.now()
	if !direct || now.Sub(since) < callStrayGrace {
		w.mu.Unlock()
		return
	}
	w.pruneLocked(now)
	key := service + "|" + dest
	s, ok := w.seen[key]
	if !ok {
		s = &callStray{service: service, dest: dest}
		w.seen[key] = s
	}
	s.addr, s.lastSeen = addr, now
	s.flows++
	shouldLog := now.Sub(s.loggedAt) >= callStrayLogEvery
	if shouldLog {
		s.loggedAt = now
	}
	w.mu.Unlock()

	if !shouldLog || w.logf == nil {
		return
	}
	name := "Google Meet"
	if service == callServiceTeams {
		name = "Microsoft Teams"
	}
	w.logf("call-watch: %s calls are set to go direct, but media to %s went through the proxy (%s); if calls are slow, add a direct rule for it", name, addr, dest)
}

// classify says which call service a flow belongs to, if any. media is
// false for a flow that may be the app's signaling rather than a call.
func (w *callWatch) classify(ip net.IP, host string, port int) (service, dest, addr string, media bool) {
	if net.ParseIP(host) != nil {
		host = ""
	}
	if host != "" {
		for _, p := range groups.TeamsRelayPatterns {
			if rules.Match(p, host) {
				return callServiceTeams, host, net.JoinHostPort(host, strconv.Itoa(port)), true
			}
		}
		return "", "", "", false
	}
	v4 := ip.To4()
	if v4 == nil {
		return "", "", "", false
	}
	addr = net.JoinHostPort(v4.String(), strconv.Itoa(port))
	prefix := (&net.IPNet{IP: v4.Mask(net.CIDRMask(24, 32)), Mask: net.CIDRMask(24, 32)}).String()
	if inNets(w.teams, v4) {
		// The ranges also hold Teams' web endpoints; media is UDP 3478-3481.
		return callServiceTeams, prefix, addr, port >= 3478 && port <= 3481
	}
	if !groups.GoogleMeetMediaPort(port) {
		return "", "", "", false
	}
	// Google addresses only: 3478 is every STUN/TURN server's port.
	if !inNets(w.meet, v4) {
		if gk, _, _ := groups.GroupForKey(v4.String()); gk != "google-media" {
			return "", "", "", false
		}
	}
	return callServiceMeet, prefix, addr, true
}

// pruneLocked drops records past retention, then the oldest over the cap.
func (w *callWatch) pruneLocked(now time.Time) {
	for k, s := range w.seen {
		if now.Sub(s.lastSeen) > callStrayRetention {
			delete(w.seen, k)
		}
	}
	for len(w.seen) >= callStrayMax {
		var oldest string
		for k, s := range w.seen {
			if oldest == "" || s.lastSeen.Before(w.seen[oldest].lastSeen) {
				oldest = k
			}
		}
		delete(w.seen, oldest)
	}
}

// snapshot lists the destinations seen within retention, most recent first.
// Never nil, so the DTO encodes an empty list rather than null.
func (w *callWatch) snapshot() []ipc.CallStrayDTO {
	out := []ipc.CallStrayDTO{}
	if w == nil {
		return out
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	var live []*callStray
	for _, s := range w.seen {
		if now.Sub(s.lastSeen) <= callStrayRetention {
			live = append(live, s)
		}
	}
	sort.Slice(live, func(i, j int) bool { return live[i].lastSeen.After(live[j].lastSeen) })
	for _, s := range live {
		out = append(out, ipc.CallStrayDTO{
			Service:  s.service,
			Dest:     s.dest,
			Addr:     s.addr,
			Flows:    s.flows,
			LastSeen: s.lastSeen.Format(time.RFC3339),
		})
	}
	return out
}

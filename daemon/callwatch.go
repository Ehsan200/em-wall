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

// Call media that went through a proxy when it should leave direct.
//
// The google-meet and teams-media groups, applied as direct, take a call's
// media off the proxy: proxies that can't carry UDP turn it into TCP inside
// the tunnel, and the call lags. When media still reaches the proxy utun,
// the call goes slow again with nothing to say why. callWatch is the
// something. It records, per destination, and shows on the Health tab:
//
//   - meet: a raw-IP flow (no DNS name, so the address came out of the
//     call's SDP) to a Google address on a Meet media port, outside
//     Google's published Meet ranges. google-meet is a fixed list (Google
//     publishes no feed for it), so this is how a moved range shows up.
//   - teams: a flow to a Teams media relay by name, or to a raw address in
//     Microsoft's Teams media ranges. The relays are named, so these arrive
//     here only while a rule routes them: teams-media isn't applied, or an
//     existing rule with the same pattern (webrtc's relay rule, say) kept
//     its route when the group was applied.
//
// It only sees flows that reach the proxy utun, which is exactly the case
// that matters: media that already leaves direct needs no action.

const (
	callStrayRetention = 24 * time.Hour
	callStrayMax       = 64 // distinct destinations kept; the oldest goes first
	callStrayLogEvery  = time.Hour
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
	now   func() time.Time
	logf  func(string, ...any)
}

func newCallWatch(logf func(string, ...any)) *callWatch {
	return &callWatch{
		seen:  map[string]*callStray{},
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

// observe records a flow that a rule sent through the proxy. host is the
// DNS name the flow was mapped from; "" or the bare address for a flow an
// IP/CIDR rule sent. Safe on a nil receiver.
func (w *callWatch) observe(ip net.IP, host string, port int) {
	if w == nil {
		return
	}
	if net.ParseIP(host) != nil {
		host = ""
	}
	service, dest, addr := w.classify(ip, host, port)
	if service == "" {
		return
	}

	w.mu.Lock()
	now := w.now()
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
	switch service {
	case callServiceMeet:
		w.logf("call-watch: Google Meet media to %s is outside the google-meet group (range %s), so it goes through the proxy; if calls are slow, add %s to your direct rules", addr, dest, dest)
	case callServiceTeams:
		w.logf("call-watch: Microsoft Teams media to %s goes through the proxy; apply the teams-media group as direct, or switch the rule that routes %s to direct", addr, dest)
	}
}

// classify says which call service a flow's media belongs to, if any.
func (w *callWatch) classify(ip net.IP, host string, port int) (service, dest, addr string) {
	if host != "" {
		for _, p := range groups.TeamsRelayPatterns {
			if rules.Match(p, host) {
				return callServiceTeams, host, net.JoinHostPort(host, strconv.Itoa(port))
			}
		}
		return "", "", ""
	}
	v4 := ip.To4()
	if v4 == nil {
		return "", "", ""
	}
	addr = net.JoinHostPort(v4.String(), strconv.Itoa(port))
	prefix := (&net.IPNet{IP: v4.Mask(net.CIDRMask(24, 32)), Mask: net.CIDRMask(24, 32)}).String()
	if inNets(w.teams, v4) {
		// A raw address in these ranges came out of a Teams call's SDP.
		return callServiceTeams, prefix, addr
	}
	if !groups.GoogleMeetMediaPort(port) || inNets(w.meet, v4) {
		return "", "", ""
	}
	// Google addresses only: 3478 is every STUN/TURN server's port.
	if gk, _, _ := groups.GroupForKey(v4.String()); gk != "google-media" {
		return "", "", ""
	}
	return callServiceMeet, prefix, addr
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

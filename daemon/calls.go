package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ehsan/em-wall/core/decision"
	"github.com/ehsan/em-wall/core/groups"
	"github.com/ehsan/em-wall/core/ipc"
	"github.com/ehsan/em-wall/core/proxy"
	"github.com/ehsan/em-wall/core/rules"
)

// Call switches: a call's media leaves direct when that is faster.
//
// Google Meet and Microsoft Teams send audio and video as UDP to relays the
// services publish the addresses of. When a rule routes those addresses, the
// media takes the detour through the proxy, and on a proxy that carries no
// UDP it falls back to TCP inside the tunnel: calls lag and freeze. With a
// service's switch on (SettingCallsMeet, SettingCallsTeams), em-wall times
// both ways to the service's own relay with a few STUN requests and sends
// the media direct while that is clearly faster. No rule is touched:
//
//   - addresses: reconcileIPRoutes gives each published media range that a
//     rule routes a narrower route through the default gateway (iproutes.go);
//   - names: Teams names its relays, so while Teams is direct those names are
//     answered with their real address instead of a FakeIP (overrideDecision).
//
// Everything else — sign-in, chat, the page itself — keeps following the
// rules. If direct UDP is blocked, or a route won't install, the media stays
// on the proxy.
//
// Off by default: a direct call shows the service the user's real address.
//
// Moving media between the two ways changes its source address, which drops
// the call until it reconnects. So a change waits for the call to end
// (Pending), except when the direct way has stopped answering altogether.

const (
	callCheckEvery   = 5 * time.Minute
	callRecheckEvery = 45 * time.Second // while a change waits, or direct just failed
	callFirstCheck   = 10 * time.Second // let xray come up first
	callSettle       = 5 * time.Second  // after a network change
	callCheckTimeout = 8 * time.Second

	stunTries   = 5
	stunTimeout = time.Second

	// A way must win by a margin, or two close ones would keep trading places.
	callGoDirectBelow   = 0.85 // of the proxy's round trip
	callLeaveDirectOver = 1.15
	// Failed checks in a row before media leaves the direct way mid-call.
	callDirectMisses = 2
)

type callService struct {
	key, name, setting string
	ranges             []netip.Prefix
	names              []string // relay name patterns; nil when relays are only addresses
	probeHost          string   // relay to time: a name, or an address
	probePort          int
}

var callServices = []callService{
	{
		key: callServiceMeet, name: "Google Meet", setting: ipc.SettingCallsMeet,
		ranges: mustPrefixes(groups.GoogleMeetMediaRanges),
		// Google's anycast STUN/TURN address inside the Meet ranges.
		probeHost: "74.125.250.129", probePort: 19302,
	},
	{
		key: callServiceTeams, name: "Microsoft Teams", setting: ipc.SettingCallsTeams,
		ranges: mustPrefixes(groups.TeamsMediaRanges),
		names:  groups.TeamsRelayPatterns,
		// Resolves to the nearest relay, seen from whoever asks.
		probeHost: "worldaz.relay.teams.microsoft.com", probePort: 3478,
	},
}

func mustPrefixes(cidrs []string) []netip.Prefix {
	out := make([]netip.Prefix, len(cidrs))
	for i, c := range cidrs {
		out[i] = netip.MustParsePrefix(c).Masked()
	}
	return out
}

// someAddr is an address inside r, not its network address where it has one.
func someAddr(r netip.Prefix) netip.Addr {
	if r.IsSingleIP() {
		return r.Addr()
	}
	return r.Addr().Next()
}

// callTiming is what a few STUN requests over one way showed.
type callTiming struct {
	median time.Duration
	ok     bool // at least half of them were answered
}

type callState struct {
	enabled, direct bool
	since           time.Time // when direct last became true
	reason          string
	pending         bool
	misses          int  // checks in a row the direct way failed
	fresh           bool // the network changed: no call survived it, so nothing to protect
	iface           string
	directRTT       callTiming
	proxyRTT        callTiming
	via             string
	checkedAt       time.Time
}

// callActive is what the DNS path, the route sync and the leak detector
// read. Replaced whole on every change.
type callActive struct {
	ranges []netip.Prefix
	names  []string
	since  map[string]time.Time // by service
}

type callDirect struct {
	d     *handlerDeps
	now   func() time.Time
	wake  chan struct{}
	watch *callWatch

	// Tests replace these.
	timeDirect  func(ctx context.Context, s callService) (callTiming, error)
	timeRouted  func(ctx context.Context, s callService, iface string) (callTiming, string)
	mediaDirect func(ctx context.Context) bool
	leavesBy    func(ctx context.Context, a netip.Addr) string // interface
	flushNames  func()

	checkMu sync.Mutex  // one check at a time
	busy    atomic.Bool // a check is running, or asked for

	mu     sync.Mutex
	state  map[string]*callState
	active atomic.Pointer[callActive]
}

func newCallDirect(d *handlerDeps, watch *callWatch) *callDirect {
	c := &callDirect{d: d, now: time.Now, wake: make(chan struct{}, 1), watch: watch,
		flushNames: flushDNSCache, state: map[string]*callState{}}
	c.timeDirect, c.timeRouted = c.stunDirect, c.stunRouted
	c.mediaDirect, c.leavesBy = directMediaFlowing, kernelRouteIface
	for _, s := range callServices {
		c.state[s.key] = &callState{reason: ipc.CallReasonOff}
	}
	c.active.Store(&callActive{})
	return c
}

// load reads the switches. Call before the first reconcile.
func (c *callDirect) load(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range callServices {
		if v, _ := c.d.store.GetSetting(ctx, s.setting, "false"); v == "true" {
			st := c.state[s.key]
			st.enabled, st.reason = true, ipc.CallReasonChecking
		}
	}
}

// directRanges are the ranges that must leave direct right now.
func (c *callDirect) directRanges() []netip.Prefix {
	if c == nil {
		return nil
	}
	return c.active.Load().ranges
}

// directName reports whether name is a call relay that goes direct now.
func (c *callDirect) directName(name string) bool {
	if c == nil {
		return false
	}
	for _, p := range c.active.Load().names {
		if rules.Match(p, name) {
			return true
		}
	}
	return false
}

// directSince is when service's media last started going direct.
func (c *callDirect) directSince(service string) (time.Time, bool) {
	if c == nil {
		return time.Time{}, false
	}
	at, ok := c.active.Load().since[service]
	return at, ok
}

// publishLocked rebuilds active from state. Called with mu held.
func (c *callDirect) publishLocked() {
	a := &callActive{since: map[string]time.Time{}}
	for _, s := range callServices {
		if st := c.state[s.key]; st.direct {
			a.ranges = append(a.ranges, s.ranges...)
			a.names = append(a.names, s.names...)
			a.since[s.key] = st.since
		}
	}
	c.active.Store(a)
}

// kick asks for a check soon.
func (c *callDirect) kick() {
	if c == nil {
		return
	}
	c.busy.Store(true)
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *callDirect) run(ctx context.Context) {
	if c == nil {
		return
	}
	t := time.NewTimer(callFirstCheck)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-c.wake:
		}
		c.check(ctx)
		next := callCheckEvery
		if c.unsettled() {
			next = callRecheckEvery
		}
		t.Reset(next)
	}
}

func (c *callDirect) unsettled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, st := range c.state {
		if st.enabled && (st.pending || st.misses > 0) {
			return true
		}
	}
	return false
}

// settingChanged applies a switch. Off takes effect at once, even in a
// call: the user asked for it.
func (c *callDirect) settingChanged(ctx context.Context, key, value string) {
	if c == nil {
		return
	}
	for _, s := range callServices {
		if s.setting != key {
			continue
		}
		on := value == "true"
		c.mu.Lock()
		st := c.state[s.key]
		if st.enabled == on {
			c.mu.Unlock()
			return
		}
		wasDirect := st.direct
		*st = callState{enabled: on, reason: ipc.CallReasonOff}
		if on {
			st.reason = ipc.CallReasonChecking
		}
		c.publishLocked()
		c.mu.Unlock()
		if wasDirect {
			c.applied(ctx, s)
		}
		log.Printf("em-walld: calls: %s direct when faster: %v", s.name, on)
		if on {
			c.kick()
		}
	}
}

// networkChanged is told that the machine is on another network. The caller
// re-syncs the routes, which named the old gateway; both ways are timed again
// once the new network has settled. Until then the media keeps its way: a
// call that reconnects on the other one would hold it there (inCall).
func (c *callDirect) networkChanged() {
	if c == nil {
		return
	}
	c.mu.Lock()
	for _, st := range c.state {
		st.misses, st.pending, st.fresh = 0, false, true
	}
	c.mu.Unlock()
	time.AfterFunc(callSettle, c.kick)
}

// rulesChanged asks for a check when a rule edit changed where a service's
// media would go.
func (c *callDirect) rulesChanged() {
	if c == nil {
		return
	}
	for _, s := range callServices {
		iface, _ := c.routedBy(s)
		c.mu.Lock()
		st := c.state[s.key]
		moved := st.enabled && !st.checkedAt.IsZero() && st.iface != iface
		c.mu.Unlock()
		if moved {
			c.kick()
			return
		}
	}
}

// routedBy is the exit the rules give s's media, by relay name or range.
// ok is false when no route rule applies, so it leaves direct anyway.
func (c *callDirect) routedBy(s callService) (iface string, ok bool) {
	e := c.d.engine
	if e == nil {
		return "", false
	}
	if len(s.names) > 0 {
		if dec := e.Decide(s.probeHost); dec.Outcome == decision.OutcomeRoute {
			return dec.Interface, true
		}
	}
	for _, r := range s.ranges {
		if dec := e.DecideIP(net.IP(someAddr(r).AsSlice())); dec.Outcome == decision.OutcomeRoute {
			return dec.Interface, true
		}
	}
	return "", false
}

// check times every switched-on service and moves its media if it should.
func (c *callDirect) check(ctx context.Context) {
	if c == nil {
		return
	}
	c.checkMu.Lock()
	defer c.checkMu.Unlock()
	c.busy.Store(true)
	defer c.busy.Store(false)
	if ctx.Err() != nil {
		return
	}

	type measured struct {
		s              callService
		iface          string
		direct, routed callTiming
		via            string
		err            error
	}
	var todo []*measured
	for _, s := range callServices {
		c.mu.Lock()
		on := c.state[s.key].enabled
		c.mu.Unlock()
		if !on {
			continue
		}
		if c.d.routesOff() {
			c.settle(s, func(st *callState) { st.reason, st.pending = ipc.CallReasonPaused, false })
			continue
		}
		iface, routed := c.routedBy(s)
		if !routed {
			was := false
			c.settle(s, func(st *callState) {
				was = st.direct
				*st = callState{enabled: true, reason: ipc.CallReasonUnrouted, checkedAt: c.now()}
			})
			if was {
				c.applied(ctx, s)
			}
			continue
		}
		todo = append(todo, &measured{s: s, iface: iface})
	}

	var wg sync.WaitGroup
	for _, m := range todo {
		wg.Add(2)
		go func() {
			defer wg.Done()
			mctx, cancel := context.WithTimeout(ctx, callCheckTimeout)
			defer cancel()
			m.direct, m.err = c.timeDirect(mctx, m.s)
		}()
		go func() {
			defer wg.Done()
			mctx, cancel := context.WithTimeout(ctx, callCheckTimeout)
			defer cancel()
			m.routed, m.via = c.timeRouted(mctx, m.s, m.iface)
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return
	}
	for _, m := range todo {
		c.settle(m.s, func(st *callState) {
			st.iface, st.via = m.iface, m.via
			st.directRTT, st.proxyRTT, st.checkedAt = m.direct, m.routed, c.now()
		})
		c.decide(ctx, m.s, errors.Is(m.err, errNoUplink))
	}
}

// settle edits s's state and publishes the result. It does nothing, and
// returns false, when the switch was turned off while a check was running.
func (c *callDirect) settle(s callService, edit func(*callState)) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.state[s.key]
	if !st.enabled {
		return false
	}
	edit(st)
	c.publishLocked()
	return true
}

// wantDirect picks a way from two timings.
func wantDirect(isDirect bool, direct, routed callTiming) (bool, string) {
	switch {
	case !direct.ok:
		return false, ipc.CallReasonBlocked
	case !routed.ok:
		return true, ipc.CallReasonProxyNoUDP
	}
	limit := callGoDirectBelow
	if isDirect {
		limit = callLeaveDirectOver
	}
	if float64(direct.median) <= limit*float64(routed.median) {
		return true, ipc.CallReasonFaster
	}
	return false, ipc.CallReasonSlower
}

// decide moves s's media to the better way, unless a call is on it.
func (c *callDirect) decide(ctx context.Context, s callService, noUplink bool) {
	c.mu.Lock()
	st := *c.state[s.key]
	c.mu.Unlock()
	want, reason := wantDirect(st.direct, st.directRTT, st.proxyRTT)
	if noUplink {
		reason = ipc.CallReasonNoNetwork
	}
	misses := 0
	if st.direct && !st.directRTT.ok {
		misses = st.misses + 1
	}

	hold := false
	if want != st.direct && !st.fresh {
		switch {
		case want:
			hold = c.watch.inCall(s.key)
		case misses >= callDirectMisses:
			// The direct way is gone, not just slower: a call on it is dead.
		case misses > 0:
			hold = true // one failed check proves little; look again soon
		default:
			hold = c.mediaDirect(ctx)
		}
	}
	if want == st.direct || hold {
		c.settle(s, func(now *callState) {
			now.reason, now.pending, now.misses, now.fresh = reason, hold, misses, false
		})
		if st.direct && c.lostRoute(ctx, s) {
			log.Printf("em-walld: calls: %s lost its direct route; putting it back", s.name)
			c.d.reconcileIPRoutes(ctx)
		}
		return
	}

	if !c.settle(s, func(now *callState) {
		now.direct, now.reason = want, reason
		now.pending, now.misses, now.fresh = false, 0, false
		if want {
			now.since = c.now()
		}
	}) {
		return
	}
	if !c.applied(ctx, s) && want {
		c.settle(s, func(now *callState) { now.direct, now.reason = false, ipc.CallReasonRouteFailed })
		c.applied(ctx, s)
		log.Printf("em-walld: calls: %s stays on the rules' way: its direct route could not be installed", s.name)
		return
	}
	way := "direct"
	if !want {
		way = "following the rules"
	}
	log.Printf("em-walld: calls: %s media now %s (%s; direct %s, %s %s)",
		s.name, way, reason, st.directRTT, st.via, st.proxyRTT)
}

// lostRoute reports whether s's media enters the proxy utun although it
// should go direct: macOS drops gateway routes when an interface goes down,
// and not every such blip shows up as a network change.
func (c *callDirect) lostRoute(ctx context.Context, s callService) bool {
	if c.d.proxyTun == "" {
		return false
	}
	for _, r := range s.ranges {
		if c.leavesBy(ctx, someAddr(r)) == c.d.proxyTun {
			return true
		}
	}
	return false
}

// kernelRouteIface asks the kernel which interface a would leave by.
func kernelRouteIface(ctx context.Context, a netip.Addr) string {
	args := []string{"-n", "get", a.String()}
	if a.Is6() {
		args = []string{"-n", "get", "-inet6", a.String()}
	}
	out, err := exec.CommandContext(ctx, "/sbin/route", args...).Output()
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(out)) {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "interface" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (t callTiming) String() string {
	if !t.ok {
		return "no answer"
	}
	return fmt.Sprintf("%d ms", t.ms())
}

func (t callTiming) ms() int {
	if !t.ok {
		return -1
	}
	return int(t.median.Round(time.Millisecond) / time.Millisecond)
}

// applied makes the routes and DNS answers follow the published state, and
// reports whether every direct route s needs is in place.
func (c *callDirect) applied(ctx context.Context, s callService) bool {
	ok := true
	for _, dest := range c.d.reconcileIPRoutes(ctx) {
		p, err := netip.ParsePrefix(dest)
		if err != nil {
			a, aerr := netip.ParseAddr(dest)
			if aerr != nil {
				continue
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		for _, r := range s.ranges {
			ok = ok && !r.Overlaps(p)
		}
	}
	if len(s.names) > 0 {
		c.flushNames() // apps hold an answer from the other way
	}
	return ok
}

func (c *callDirect) status() ipc.CallsResult {
	res := ipc.CallsResult{Services: []ipc.CallServiceDTO{}}
	if c == nil {
		return res
	}
	res.Checking = c.busy.Load()
	off := c.d.routesOff()
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range callServices {
		st := c.state[s.key]
		dto := ipc.CallServiceDTO{
			Service: s.key, Name: s.name, Setting: s.setting,
			Enabled: st.enabled, Direct: st.direct && !off, Reason: st.reason, Pending: st.pending,
			DirectMs: st.directRTT.ms(), ProxyMs: st.proxyRTT.ms(), Via: displayUpstream(st.via),
		}
		if st.enabled && off {
			dto.Reason, dto.Pending = ipc.CallReasonPaused, false
		}
		if !st.checkedAt.IsZero() {
			dto.CheckedAt = st.checkedAt.UTC().Format(time.RFC3339)
		}
		res.Services = append(res.Services, dto)
	}
	return res
}

// ---- measuring ----

var errNoUplink = errors.New("no default route")

// stunDirect times s's relay from the machine's own connection, bound to
// its interface so the routes this very feature installs don't matter.
func (c *callDirect) stunDirect(ctx context.Context, s callService) (callTiming, error) {
	up, ok := c.d.uplink(false)
	if !ok {
		return callTiming{}, errNoUplink
	}
	return c.stunBound(ctx, s, up.iface)
}

func (c *callDirect) stunBound(ctx context.Context, s callService, iface string) (callTiming, error) {
	ifc, err := net.InterfaceByName(iface)
	if err != nil {
		return callTiming{}, err
	}
	addr, err := netip.ParseAddr(s.probeHost)
	if err != nil {
		if addr, err = c.d.lookupUpstream(ctx, s.probeHost); err != nil {
			return callTiming{}, err
		}
	}
	conn, err := boundDialContext(ifc.Index)(ctx, "udp4", net.JoinHostPort(addr.String(), strconv.Itoa(s.probePort)))
	if err != nil {
		return callTiming{}, err
	}
	defer conn.Close()
	return timeSTUN(ctx, func(b []byte) error { _, err := conn.Write(b); return err }, conn.Read, conn.SetReadDeadline), nil
}

// stunRouted times s's relay the way the rules send it: through the first
// member of the binding that carries UDP, best-ranked first.
func (c *callDirect) stunRouted(ctx context.Context, s callService, iface string) (callTiming, string) {
	names := proxyNamesForInterface(iface)
	if len(names) == 0 { // a literal interface (utunN)
		t, _ := c.stunBound(ctx, s, iface)
		return t, iface
	}
	if c.d.latency != nil {
		names = c.d.latency.RankFrom(names, "")
	}
	via := names[0]
	for _, n := range names {
		if ctx.Err() != nil {
			break
		}
		p, err := c.d.proxyStore.GetByName(ctx, n)
		if err != nil || p.Protocol != proxy.ProtocolSOCKS5 {
			continue
		}
		sess, err := proxy.DialUDPAssociate(ctx, p)
		if err != nil {
			continue
		}
		t := timeSTUN(ctx, func(b []byte) error { return sess.WriteTo(b, s.probeHost, s.probePort) }, sess.Read, sess.SetReadDeadline)
		_ = sess.Close()
		if t.ok {
			return t, n
		}
	}
	return callTiming{}, via
}

// timeSTUN sends a few STUN binding requests, one at a time, and takes the
// median round trip. Three unanswered in a row end it early.
func timeSTUN(ctx context.Context, send func([]byte) error, recv func([]byte) (int, error), deadline func(time.Time) error) callTiming {
	var rtts []time.Duration
	buf := make([]byte, 1500)
	lost := 0
	for i := 0; i < stunTries && lost < 3 && ctx.Err() == nil; i++ {
		req := make([]byte, 20) // type, length, magic cookie, transaction ID
		binary.BigEndian.PutUint16(req, 0x0001)
		binary.BigEndian.PutUint32(req[4:], 0x2112A442)
		_, _ = rand.Read(req[8:])
		start := time.Now()
		until := start.Add(stunTimeout)
		if dl, ok := ctx.Deadline(); ok && dl.Before(until) {
			until = dl
		}
		if send(req) != nil || deadline(until) != nil {
			break
		}
		answered := false
		for !answered {
			n, err := recv(buf)
			if err != nil {
				break
			}
			// Anything else is a late answer to an earlier request.
			answered = n >= 20 && bytes.Equal(buf[8:20], req[8:])
		}
		if answered {
			rtts, lost = append(rtts, time.Since(start)), 0
		} else {
			lost++
		}
	}
	if len(rtts)*2 < stunTries {
		return callTiming{}
	}
	sort.Slice(rtts, func(i, j int) bool { return rtts[i] < rtts[j] })
	return callTiming{median: rtts[len(rtts)/2], ok: true}
}

// ---- is a call on the direct way? ----

const (
	mediaSampleGap = 2 * time.Second
	mediaMinIn     = 4000 // bytes per gap: well under one Opus stream
	mediaMinOut    = 400  // a muted microphone still sends RTCP
)

// directMediaFlowing reports whether some app is exchanging UDP media
// outside the proxy. Calls use unconnected sockets, for which the system's
// socket table (nettop) shows bytes but no remote address, so this can't
// tell which service it is; it errs towards "a call is on", which only
// delays a change.
func directMediaFlowing(ctx context.Context) bool {
	first, err := runNettop(ctx)
	if err != nil && len(first) == 0 {
		return false
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(mediaSampleGap):
	}
	second, err := runNettop(ctx)
	if err != nil && len(second) == 0 {
		return false
	}
	return mediaBetween(openUDPSockets(first), openUDPSockets(second))
}

func mediaBetween(before, after map[string][2]int64) bool {
	for k, b := range after {
		if a, ok := before[k]; ok && b[0]-a[0] >= mediaMinIn && b[1]-a[1] >= mediaMinOut {
			return true
		}
	}
	return false
}

// openUDPSockets picks the unconnected UDP sockets out of nettop's table:
// pid + socket → bytes in, out. em-wall's own (xray's UDP relays) are left
// out.
func openUDPSockets(b []byte) map[string][2]int64 {
	out := map[string][2]int64{}
	for _, c := range parseNettop(b) {
		if c.open && !ownProcess(c.proc) && c.proc != "mDNSResponder" {
			out[c.key] = [2]int64{c.in, c.out}
		}
	}
	return out
}

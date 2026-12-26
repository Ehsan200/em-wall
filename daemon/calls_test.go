package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ehsan/em-wall/core/decision"
	"github.com/ehsan/em-wall/core/ipc"
	"github.com/ehsan/em-wall/core/routing"
	"github.com/ehsan/em-wall/core/rules"
)

// routeRecorder is a routing.Runner that records /sbin/route calls and can
// be told to fail some.
type routeRecorder struct {
	mu    sync.Mutex
	calls []string
	fail  func(args string) bool
}

func (r *routeRecorder) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	line := strings.Join(args, " ")
	r.calls = append(r.calls, line)
	if r.fail != nil && r.fail(line) {
		return []byte("route: writing to routing socket: Network is unreachable"), errors.New("exit status 1")
	}
	return nil, nil
}

func (r *routeRecorder) ran(sub string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.calls {
		if strings.Contains(c, sub) {
			return true
		}
	}
	return false
}

// routesOf maps every installed destination to where it goes.
func routesOf(m *routing.Manager) map[string]string {
	out := map[string]string{}
	for _, a := range m.Active() {
		to := a.Interface
		if a.Gateway != "" {
			to += " via " + a.Gateway
		}
		out[a.Host] = to
	}
	return out
}

func routeDeps(t *testing.T) (*handlerDeps, *routeRecorder) {
	t.Helper()
	d := newTestDeps(t)
	rec := &routeRecorder{}
	d.router = routing.New(rec)
	d.proxyTun = "utun9"
	d.uplinkFn = func(v6 bool) (uplink, bool) { return uplink{iface: "en0", gateway: "192.168.1.1"}, !v6 }
	return d, rec
}

func reload(t *testing.T, d *handlerDeps) {
	t.Helper()
	if err := d.engine.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// A direct rule inside a routed range gets its own route out, the range
// around it stays whole, and deleting the rule removes the exception.
func TestReconcileIPRoutes_DirectRuleInsideARoutedRange(t *testing.T) {
	d, _ := routeDeps(t)
	ctx := context.Background()
	addRule(t, d, "74.125.0.0/16", "xray:jojo")
	allow, err := d.store.Add(ctx, rules.Rule{Pattern: "74.125.250.0/24", Action: rules.ActionAllow, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if missing := d.reconcileIPRoutes(ctx); len(missing) != 0 {
		t.Fatalf("missing %v", missing)
	}
	got := routesOf(d.router)
	if len(got) != 2 || got["74.125.0.0/16"] != "utun9" || got["74.125.250.0/24"] != "en0 via 192.168.1.1" {
		t.Fatalf("routes = %v", got)
	}
	if v, _ := d.store.GetSetting(ctx, directRoutesSetting, ""); v != "74.125.250.0/24" {
		t.Fatalf("recorded direct routes = %q", v)
	}

	// Another network: the exception names the new router.
	d.uplinkFn = func(bool) (uplink, bool) { return uplink{iface: "en1", gateway: "10.0.0.1"}, true }
	d.reconcileIPRoutes(ctx)
	if got := routesOf(d.router); got["74.125.250.0/24"] != "en1 via 10.0.0.1" {
		t.Fatalf("after a network change: %v", got)
	}

	if err := d.store.Delete(ctx, allow.ID); err != nil {
		t.Fatal(err)
	}
	d.reconcileIPRoutes(ctx)
	if got := routesOf(d.router); len(got) != 1 || got["74.125.0.0/16"] != "utun9" {
		t.Fatalf("after deleting the exception: %v", got)
	}
}

// No network, or a route that won't install: the traffic stays on the wider
// route, and the caller is told.
func TestReconcileIPRoutes_ReportsMissingDirectRoutes(t *testing.T) {
	d, rec := routeDeps(t)
	ctx := context.Background()
	addRule(t, d, "74.125.0.0/16", "xray:jojo")
	if _, err := d.store.Add(ctx, rules.Rule{Pattern: "74.125.250.0/24", Action: rules.ActionAllow, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	d.uplinkFn = func(bool) (uplink, bool) { return uplink{}, false }
	if missing := d.reconcileIPRoutes(ctx); len(missing) != 1 || missing[0] != "74.125.250.0/24" {
		t.Fatalf("no uplink: missing = %v", missing)
	}
	d.uplinkFn = func(bool) (uplink, bool) { return uplink{iface: "en0", gateway: "192.168.1.1"}, true }
	rec.fail = func(args string) bool { return strings.Contains(args, "add") && strings.Contains(args, "192.168.1.1") }
	if missing := d.reconcileIPRoutes(ctx); len(missing) != 1 {
		t.Fatalf("failed install: missing = %v", missing)
	}
	if got := routesOf(d.router); got["74.125.0.0/16"] != "utun9" {
		t.Fatalf("the wider route is gone: %v", got)
	}
}

func TestDropLeftoverRoutes(t *testing.T) {
	d, rec := routeDeps(t)
	ctx := context.Background()
	if err := d.store.SetSetting(ctx, directRoutesSetting, "74.125.250.0/24,74.125.247.128/32"); err != nil {
		t.Fatal(err)
	}
	d.dropLeftoverRoutes(ctx)
	if !rec.ran("delete -net 74.125.250.0/24") || !rec.ran("74.125.247.128") {
		t.Fatalf("leftovers not deleted: %v", rec.calls)
	}
	if v, _ := d.store.GetSetting(ctx, directRoutesSetting, "x"); v != "" {
		t.Fatalf("record kept: %q", v)
	}
}

func TestUplinkFrom(t *testing.T) {
	for in, want := range map[string]uplink{
		"en0|192.168.1.1|ABC": {iface: "en0", gateway: "192.168.1.1"},
		"utun4||XYZ":          {iface: "utun4"},
		"en0|fe80::1|ABC":     {iface: "en0", gateway: "fe80::1%en0"},
		"en0|fe80::1%en0|ABC": {iface: "en0", gateway: "fe80::1%en0"},
	} {
		if got, ok := uplinkFrom(in); !ok || got != want {
			t.Errorf("uplinkFrom(%q) = %+v, %v; want %+v", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "||"} {
		if got, ok := uplinkFrom(in); ok {
			t.Errorf("uplinkFrom(%q) = %+v, want none", in, got)
		}
	}
}

// callRig is a call switch over a real store, engine and route manager with
// scripted timings.
type callRig struct {
	t       *testing.T
	d       *handlerDeps
	c       *callDirect
	rec     *routeRecorder
	watch   *callWatch
	direct  callTiming
	routed  callTiming
	onAir   bool // direct media flowing
	leaves  func(netip.Addr) string
	flushed int
}

func rtt(n int) callTiming { return callTiming{median: time.Duration(n) * time.Millisecond, ok: true} }

func newCallRig(t *testing.T) *callRig {
	d, rec := routeDeps(t)
	rig := &callRig{t: t, d: d, rec: rec, watch: newCallWatch(nil), direct: rtt(168), routed: rtt(304)}
	c := newCallDirect(d, rig.watch)
	c.timeDirect = func(context.Context, callService) (callTiming, error) { return rig.direct, nil }
	c.timeRouted = func(context.Context, callService, string) (callTiming, string) { return rig.routed, "_xray_jojo" }
	c.mediaDirect = func(context.Context) bool { return rig.onAir }
	c.flushNames = func() { rig.flushed++ }
	c.leavesBy = func(_ context.Context, a netip.Addr) string {
		if rig.leaves == nil {
			return "en0"
		}
		return rig.leaves(a)
	}
	rig.watch.directSince = c.directSince
	d.calls, rig.c = c, c
	addRule(t, d, "74.125.0.0/16", "xray:jojo")
	addRule(t, d, "142.250.0.0/15", "xray:jojo")
	addRule(t, d, "*.microsoft.com", "xray:jojo")
	reload(t, d)
	d.reconcileIPRoutes(context.Background())
	return rig
}

func (r *callRig) set(key string, on bool) {
	v := "false"
	if on {
		v = "true"
	}
	if err := r.d.store.SetSetting(context.Background(), key, v); err != nil {
		r.t.Fatal(err)
	}
	r.c.settingChanged(context.Background(), key, v)
}

func (r *callRig) check() ipc.CallServiceDTO {
	r.c.check(context.Background())
	return r.meet()
}

func (r *callRig) meet() ipc.CallServiceDTO  { return r.c.status().Services[0] }
func (r *callRig) teams() ipc.CallServiceDTO { return r.c.status().Services[1] }

func (r *callRig) wantMeetDirect(want bool) {
	r.t.Helper()
	_, installed := routesOf(r.d.router)["74.125.250.0/24"]
	if s := r.meet(); s.Direct != want || installed != want {
		r.t.Fatalf("meet = %+v, route installed %v; want direct %v", s, installed, want)
	}
}

func TestCallSwitch_OffByDefault(t *testing.T) {
	rig := newCallRig(t)
	rig.c.load(context.Background())
	if s := rig.check(); s.Enabled || s.Reason != ipc.CallReasonOff {
		t.Fatalf("meet = %+v", s)
	}
	rig.wantMeetDirect(false)
}

func TestCallSwitch_GoesDirectWhenFasterAndBackWhenTurnedOff(t *testing.T) {
	rig := newCallRig(t)
	rig.set(ipc.SettingCallsMeet, true)
	s := rig.check()
	if s.Reason != ipc.CallReasonFaster || s.DirectMs != 168 || s.ProxyMs != 304 || s.Via != "jojo" {
		t.Fatalf("meet = %+v", s)
	}
	rig.wantMeetDirect(true)
	got := routesOf(rig.d.router)
	for dest, want := range map[string]string{
		"74.125.0.0/16": "utun9", "142.250.0.0/15": "utun9",
		"74.125.250.0/24": "en0 via 192.168.1.1", "142.250.82.0/24": "en0 via 192.168.1.1", "74.125.247.128": "en0 via 192.168.1.1",
	} {
		if got[dest] != want && got[dest+"/32"] != want {
			t.Errorf("%s → %q, want %q (all: %v)", dest, got[dest], want, got)
		}
	}
	if rig.teams().Enabled {
		t.Error("the Meet switch turned Teams on")
	}

	// Off applies at once, even with a call on.
	rig.onAir = true
	rig.set(ipc.SettingCallsMeet, false)
	rig.wantMeetDirect(false)
	if s := rig.meet(); s.Reason != ipc.CallReasonOff {
		t.Fatalf("meet = %+v", s)
	}
	// Survives a restart.
	rig.set(ipc.SettingCallsMeet, true)
	c := newCallDirect(rig.d, rig.watch)
	c.load(context.Background())
	if !c.status().Services[0].Enabled {
		t.Error("the switch wasn't restored")
	}
}

// Turning the switch off while a check is measuring must win.
func TestCallSwitch_TurnedOffDuringACheck(t *testing.T) {
	rig := newCallRig(t)
	rig.set(ipc.SettingCallsMeet, true)
	rig.c.timeDirect = func(context.Context, callService) (callTiming, error) {
		rig.set(ipc.SettingCallsMeet, false)
		return rtt(10), nil
	}
	rig.check()
	rig.wantMeetDirect(false)
	if s := rig.meet(); s.Enabled || s.Reason != ipc.CallReasonOff {
		t.Fatalf("meet = %+v", s)
	}
}

func TestWantDirect(t *testing.T) {
	none := callTiming{}
	for _, tc := range []struct {
		name           string
		is             bool
		direct, routed callTiming
		want           bool
		reason         string
	}{
		{"clearly faster", false, rtt(168), rtt(304), true, ipc.CallReasonFaster},
		{"a little faster is not enough", false, rtt(270), rtt(304), false, ipc.CallReasonSlower},
		{"stays while about equal", true, rtt(330), rtt(304), true, ipc.CallReasonFaster},
		{"leaves when clearly slower", true, rtt(360), rtt(304), false, ipc.CallReasonSlower},
		{"direct UDP blocked", true, none, rtt(304), false, ipc.CallReasonBlocked},
		{"proxy without UDP", false, rtt(400), none, true, ipc.CallReasonProxyNoUDP},
		{"nothing answers", false, none, none, false, ipc.CallReasonBlocked},
	} {
		if got, reason := wantDirect(tc.is, tc.direct, tc.routed); got != tc.want || reason != tc.reason {
			t.Errorf("%s: %v %s, want %v %s", tc.name, got, reason, tc.want, tc.reason)
		}
	}
}

func TestCallSwitch_WaitsForTheCallToEnd(t *testing.T) {
	rig := newCallRig(t)
	end := rig.watch.begin(net.ParseIP("74.125.250.129"), "", 19305)
	rig.set(ipc.SettingCallsMeet, true)
	if s := rig.check(); !s.Pending || s.Direct {
		t.Fatalf("moved during a proxied call: %+v", s)
	}
	if !rig.c.unsettled() {
		t.Error("a pending change must be looked at again soon")
	}
	end()
	if s := rig.check(); s.Pending || !s.Direct {
		t.Fatalf("after the call: %+v", s)
	}

	// The other way round: slower now, but a call is on.
	rig.onAir, rig.direct = true, rtt(900)
	if s := rig.check(); !s.Pending || !s.Direct {
		t.Fatalf("moved during a direct call: %+v", s)
	}
	rig.onAir = false
	if s := rig.check(); s.Pending || s.Direct || s.Reason != ipc.CallReasonSlower {
		t.Fatalf("after the call: %+v", s)
	}
	rig.wantMeetDirect(false)
}

// One failed check is a blip; two mean the direct way is gone, call or not.
func TestCallSwitch_LeavesADeadDirectWay(t *testing.T) {
	rig := newCallRig(t)
	rig.set(ipc.SettingCallsMeet, true)
	rig.check()
	rig.onAir, rig.direct = true, callTiming{}
	if s := rig.check(); !s.Direct || !s.Pending {
		t.Fatalf("one failed check moved it: %+v", s)
	}
	if s := rig.check(); s.Direct || s.Reason != ipc.CallReasonBlocked || s.DirectMs != -1 {
		t.Fatalf("two failed checks: %+v", s)
	}
	rig.wantMeetDirect(false)
}

// macOS dropped the gateway route without a network event: put it back.
func TestCallSwitch_PutsALostRouteBack(t *testing.T) {
	rig := newCallRig(t)
	rig.set(ipc.SettingCallsMeet, true)
	rig.check()
	rig.rec.mu.Lock()
	rig.rec.calls = nil
	rig.rec.mu.Unlock()
	if rig.check(); rig.rec.ran("add") {
		t.Fatalf("re-synced with the route in place: %v", rig.rec.calls)
	}
	rig.leaves = func(a netip.Addr) string {
		if a == netip.MustParseAddr("74.125.250.1") {
			return "utun9"
		}
		return "en0"
	}
	if rig.check(); !rig.rec.ran("add -net 74.125.250.0/24 192.168.1.1") {
		t.Fatalf("lost route not re-added: %v", rig.rec.calls)
	}
}

func TestKernelRouteIface(t *testing.T) {
	if got := kernelRouteIface(context.Background(), netip.MustParseAddr("127.0.0.1")); got != "lo0" {
		t.Errorf("127.0.0.1 leaves by %q, want lo0", got)
	}
}

// After a network change there is no call left to protect.
func TestCallSwitch_NetworkChangeDecidesAtOnce(t *testing.T) {
	rig := newCallRig(t)
	rig.set(ipc.SettingCallsMeet, true)
	rig.check()
	rig.onAir, rig.direct = true, callTiming{}
	rig.c.networkChanged()
	if s := rig.check(); s.Direct || s.Pending {
		t.Fatalf("held on a network that has no direct UDP: %+v", s)
	}
}

func TestCallSwitch_RouteWontInstall(t *testing.T) {
	rig := newCallRig(t)
	rig.rec.fail = func(args string) bool { return strings.Contains(args, "add") && strings.Contains(args, "192.168.1.1") }
	rig.set(ipc.SettingCallsMeet, true)
	if s := rig.check(); s.Direct || s.Reason != ipc.CallReasonRouteFailed {
		t.Fatalf("meet = %+v", s)
	}
	rig.wantMeetDirect(false)
}

func TestCallSwitch_UnroutedAndPaused(t *testing.T) {
	rig := newCallRig(t)
	rig.set(ipc.SettingCallsMeet, true)
	rig.check()
	rig.d.engine.SetMode(decision.ModeOff)
	if s := rig.check(); s.Direct || s.Reason != ipc.CallReasonPaused {
		t.Fatalf("while off: %+v", s)
	}
	rig.d.engine.SetMode(decision.ModeOn)
	for _, r := range patternSet(t, rig.d) {
		if err := rig.d.store.Delete(context.Background(), r.ID); err != nil {
			t.Fatal(err)
		}
	}
	reload(t, rig.d)
	if s := rig.check(); s.Direct || s.Reason != ipc.CallReasonUnrouted {
		t.Fatalf("without rules: %+v", s)
	}
}

// Teams names its relays, so while it is direct those names are answered
// with their real address, and only those.
func TestCallSwitch_TeamsRelayNames(t *testing.T) {
	rig := newCallRig(t)
	const relay = "gateway-world.az.relay.teams.microsoft.com"
	dec := func(name string) decision.Decision {
		return rig.d.overrideDecision(name, rig.d.engine.Decide(name))
	}
	if got := dec(relay); got.Outcome != decision.OutcomeRoute {
		t.Fatalf("switch off: %+v", got)
	}
	rig.set(ipc.SettingCallsTeams, true)
	rig.check()
	if s := rig.teams(); !s.Direct {
		t.Fatalf("teams = %+v", s)
	}
	if rig.flushed == 0 {
		t.Error("apps still hold the old answers")
	}
	if got := dec(relay); got.Outcome != decision.OutcomeAllow || got.Pattern != "*.microsoft.com" {
		t.Errorf("relay: %+v", got)
	}
	if got := dec("teams.microsoft.com"); got.Outcome != decision.OutcomeRoute {
		t.Errorf("sign-in and chat must keep their rule: %+v", got)
	}
	if _, err := rig.d.store.Add(context.Background(), rules.Rule{Pattern: relay, Action: rules.ActionBlock, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	reload(t, rig.d)
	if got := dec(relay); got.Outcome != decision.OutcomeBlock {
		t.Errorf("a block rule lost: %+v", got)
	}
}

// Meet's direct media is not a leak, and neither is a direct rule's range.
func TestMeantDirect(t *testing.T) {
	rig := newCallRig(t)
	ctx := context.Background()
	meet, other := netip.MustParseAddr("74.125.250.129"), netip.MustParseAddr("74.125.1.1")
	if rig.d.meantDirect(meet) {
		t.Fatal("the switch is off")
	}
	rig.set(ipc.SettingCallsMeet, true)
	rig.check()
	if !rig.d.meantDirect(meet) || rig.d.meantDirect(other) {
		t.Fatal("want only the media ranges")
	}
	if _, err := rig.d.store.Add(ctx, rules.Rule{Pattern: "74.125.1.0/24", Action: rules.ActionAllow, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	reload(t, rig.d)
	if !rig.d.meantDirect(other) {
		t.Error("an allow rule means direct")
	}
}

func TestCallsNilSafe(t *testing.T) {
	var c *callDirect
	c.kick()
	c.check(context.Background())
	c.networkChanged()
	c.rulesChanged()
	c.settingChanged(context.Background(), ipc.SettingCallsMeet, "true")
	if c.directRanges() != nil || c.directName("x") {
		t.Error("nil switch sends something direct")
	}
	if b, _ := json.Marshal(c.status()); string(b) != `{"services":[],"checking":false}` {
		t.Errorf("status = %s", b)
	}
}

// timeSTUN against a local echo that answers like a STUN server.
func TestTimeSTUN(t *testing.T) {
	srv, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	answer := make(chan bool, 1)
	answer <- true
	go func() {
		buf := make([]byte, 1500)
		on := true
		for {
			n, from, err := srv.ReadFrom(buf)
			if err != nil {
				return
			}
			select {
			case on = <-answer:
			default:
			}
			if on && n == 20 {
				_, _ = srv.WriteTo([]byte("noise that is not an answer"), from)
				buf[0] = 0x01 // binding success
				_, _ = srv.WriteTo(buf[:n], from)
			}
		}
	}()
	run := func() callTiming {
		c, err := net.Dial("udp4", srv.LocalAddr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		defer cancel()
		return timeSTUN(ctx, func(b []byte) error { _, err := c.Write(b); return err }, c.Read, c.SetReadDeadline)
	}
	if got := run(); !got.ok || got.median <= 0 || got.median > time.Second {
		t.Fatalf("answered: %+v", got)
	}
	answer <- false
	if got := run(); got.ok {
		t.Fatalf("silent server: %+v", got)
	}
}

func TestMediaBetween(t *testing.T) {
	table := func(chromeIn, chromeOut, xrayIn string) []byte {
		return []byte(`,interface,bytes_in,bytes_out,
Google Chrome H.4711,,0,0,
udp4 *:49314<->*:*,en0,` + chromeIn + `,` + chromeOut + `,
udp4 10.0.0.2:5353<->1.1.1.1:443,en0,99999,99999,
tcp4 10.0.0.2:5003<->17.1.1.1:443,en0,10,10,
em-wall-xray.80,,0,0,
udp4 *:50000<->*:*,en0,` + xrayIn + `,` + xrayIn + `,
`)
	}
	before := openUDPSockets(table("1000", "1000", "0"))
	if len(before) != 1 {
		t.Fatalf("sockets = %v, want only Chrome's unconnected one", before)
	}
	if !mediaBetween(before, openUDPSockets(table("21000", "19000", "0"))) {
		t.Error("two-way media not seen")
	}
	if mediaBetween(before, openUDPSockets(table("1200", "1100", "900000"))) {
		t.Error("an idle socket, and xray's own traffic, taken for a call")
	}
}

package main

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/ehsan/em-wall/core/ipc"
)

// A relayed UDP flow is on the map while it is open, follows its move to
// another upstream, and leaves its bytes to the history when it ends.
func TestUDPFlowsOnMap(t *testing.T) {
	compressUDPTimers(t)
	_, dead := startStubSOCKS5UDP(t, false)
	_, live := startStubSOCKS5UDP(t, true)
	fakeIP := net.IPv4(198, 18, 0, 7)
	pf := udpTestForwarder(t, fakeIP, "example.com", []string{"dead", "live"}, map[string]int{"dead": dead, "live": live})
	pf.live = newLiveConns(nil)
	pf.live.deltas() // the history's baseline

	client, done := startFlow(t, pf, fakeIP, 51010)
	pump(t, client)
	buf := make([]byte, 64)
	for i := 0; i < 3; i++ {
		_ = client.SetReadDeadline(time.Now().Add(10 * time.Second))
		if _, err := client.Read(buf); err != nil {
			t.Fatal(err)
		}
	}
	fs := pf.live.flows(time.Now())
	if len(fs) != 1 {
		t.Fatalf("flows = %+v, want one", fs)
	}
	f := fs[0]
	if f.name != "live" || f.flow.Host != "example.com" || !f.flow.quic() || f.flow.Call != "" {
		t.Errorf("flow = %+v, want QUIC to example.com through live", f)
	}
	if f.up == 0 || f.down < 8 { // two answers are counted before the third is handed over
		t.Errorf("bytes = %d up, %d down", f.up, f.down)
	}

	_ = client.Close()
	<-done
	if fs := pf.live.flows(time.Now()); len(fs) != 0 {
		t.Errorf("still on the map after it ended: %+v", fs)
	}
	moved := map[string]flowBytes{}
	for _, d := range pf.live.deltas() {
		moved[d.name] = d.bytes
	}
	if moved["dead"].up == 0 || moved["dead"].down != 0 || moved["live"].down < 12 {
		t.Errorf("history got %+v, want the unanswered bytes on dead and the rest on live", moved)
	}
}

// A path change must not reach UDP flows: they have their own watchdog.
func TestUDPFlowsAreNotSwept(t *testing.T) {
	l := newLiveConns(nil)
	m := l.trackUDP("a", connFlow{Host: "x"})
	if n := l.markStale(map[string]bool{"a": true}); n != 0 {
		t.Errorf("marked %d UDP flows stale", n)
	}
	if n := l.closeAll(); n != 0 || len(l.flows(time.Now())) != 1 {
		t.Errorf("closed %d", n)
	}
	m.end()
	m.move("b") // a late re-association must not bring it back
	if n := len(l.flows(time.Now())); n != 0 {
		t.Errorf("%d flows after end", n)
	}
}

// A call is drawn apart from its service's other traffic, on the live map
// and in the history.
func TestMapCalls(t *testing.T) {
	env := mapFixture()
	call := connFlow{DestIP: ipAms, Port: 19305, RuleID: 2, UDP: true, Call: callServiceMeet}
	quic := connFlow{DestIP: ipAms, Port: 443, RuleID: 2, UDP: true}
	tcp := connFlow{DestIP: ipAms, Port: 443, RuleID: 2}
	flows := buildMapFlows([]liveFlow{
		{name: "_xray_solo", flow: call, rateDown: 9000}, {name: "_xray_solo", flow: quic, rateDown: 500}, {name: "_xray_solo", flow: tcp, rateDown: 100},
	}, env, testLocator(), ipc.MapPathsParams{})
	if len(flows) != 2 {
		t.Fatalf("flows = %+v, want the call and the rest", flows)
	}
	if c := flows[0]; c.Call != "meet" || c.GroupName != "Meet call" || c.Conns != 1 || c.Quic != 0 || c.Iface != "xray:solo" {
		t.Errorf("call = %+v", c)
	}
	if r := flows[1]; r.Call != "" || r.Conns != 2 || r.Quic != 1 {
		t.Errorf("rest = %+v, want 2 connections, 1 QUIC", r)
	}

	rig := newHistRig()
	rig.tick(histDelta{name: "_xray_solo", flow: call, bytes: flowBytes{100, 9000}, open: true},
		histDelta{name: "_xray_solo", flow: quic, bytes: flowBytes{10, 500}, open: true})
	got := rig.render(0)
	if len(got.Paths) != 2 || got.Paths[0].Flow.Call == got.Paths[1].Flow.Call {
		t.Fatalf("history paths = %+v, want the call apart", got.Paths)
	}
	quics := 0
	for _, f := range got.Samples[0].Flows {
		quics += f.Quic
	}
	if quics != 1 {
		t.Errorf("history counts %d QUIC flows, want 1", quics)
	}
}

func TestCallAt(t *testing.T) {
	w := newCallWatch(nil)
	for _, c := range []struct {
		ip, host string
		port     int
		want     string
	}{
		{"74.125.250.10", "", 19305, "meet"},
		{"74.125.250.10", "74.125.250.10", 3478, "meet"},
		{"74.125.250.10", "", 443, ""},
		{"52.113.1.1", "", 3479, "teams"},
		{"52.113.1.1", "", 443, ""},
		{"198.18.0.9", "euaz.relay.teams.microsoft.com", 3478, "teams"},
		{"198.18.0.9", "example.com", 3478, ""},
	} {
		if got := w.callAt(net.ParseIP(c.ip), c.host, c.port); got != c.want {
			t.Errorf("%s %q:%d = %q, want %q", c.ip, c.host, c.port, got, c.want)
		}
	}
	if (*callWatch)(nil).callAt(net.IPv4(1, 1, 1, 1), "", 3478) != "" {
		t.Error("nil watch")
	}
}

// Real `nettop -m route -L 2 -n -x -J bytes_in,bytes_out` shape: the first
// sample often lacks the addresses.
func TestParseNettopRoutes(t *testing.T) {
	got := parseNettopRoutes([]byte(`,bytes_in,bytes_out,
ff02::/32 -> utun8 -> fe80::df4:76d1:fa51:d92%utun8,0,0,
,bytes_in,bytes_out,
default -> en0 -> 172.20.10.1,5,5,
172.20.10.1,9,9,
74.125.250.129,4620,5520,
74.125.250.129,80,20,
2404:6800:4001:818::2001%en0,7,8,
`))
	want := map[netip.Addr]flowBytes{
		netip.MustParseAddr("74.125.250.129"):           {5540, 4700},
		netip.MustParseAddr("2404:6800:4001:818::2001"): {8, 7},
	}
	if len(got) != 2 || len(got[0]) != 0 || len(got[1]) != len(want) {
		t.Fatalf("got %v", got)
	}
	for a, b := range want {
		if got[1][a] != b {
			t.Errorf("%s = %+v, want %+v", a, got[1][a], b)
		}
	}
}

// A call's unconnected socket is placed at the address whose counters grow
// with it.
func TestDirectCalls(t *testing.T) {
	const (
		meet  = "74.125.250.10"
		zoom  = "170.114.1.2"
		other = "45.1.2.3" // same rate as the Meet call, but a connected socket's
	)
	sec := 0
	reads := 0
	s := newDirectSampler()
	s.run = func(context.Context) ([]byte, error) {
		return []byte(fmt.Sprintf(`,interface,bytes_in,bytes_out,
mDNSResponder.683,,0,0,
udp4 *:5353<->*:*,en0,%[1]d,%[1]d,
Google Chrome H.11,,0,0,
udp4 *:50001<->*:*,en0,%[2]d,%[3]d,
udp4 *:50002<->*:*,en0,%[4]d,10,
udp4 172.20.10.2:50003<->142.250.1.1:443,en0,%[2]d,10,
udp4 172.20.10.2:50004<->`+other+`:8801,en0,%[2]d,%[3]d,
zoom.us.12,,0,0,
udp4 *:60001<->*:*,en0,%[5]d,%[5]d,
WhatsApp.13,,0,0,
udp4 *:60002<->*:*,en0,%[6]d,%[6]d,
em-wall-xray.14,,0,0,
udp4 *:60003<->*:*,en0,%[1]d,%[1]d,
`, sec*90000, sec*40000, sec*8000, sec*30, sec*150000, sec*700000)), nil
	}
	s.names = func(_ context.Context, pids []int) map[int]string {
		return map[int]string{11: "Google Chrome", 12: "zoom.us", 13: "WhatsApp", 14: "em-wall-xray"}
	}
	s.place = newUDPPlacer()
	s.place.spawn = func(f func()) { s.place.mu.Unlock(); f(); s.place.mu.Lock() } // refresh holds the lock
	s.place.now = func() time.Time { return time.Unix(int64(1000+sec), 0) }
	s.place.read = func(context.Context) ([]byte, error) {
		reads++
		// Headers on top, and unrelated entries. The first sample is cut short.
		return []byte(fmt.Sprintf(",bytes_in,bytes_out,\n9.9.9.9,500,500,\n,bytes_in,bytes_out,\n%s,%d,%d,\n%s,%d,%d,\n%s,%d,%d,\n9.9.9.9,500,500,\n8.8.4.4,%d,20,\n",
			meet, 100+sec*42000, 100+sec*10500, zoom, sec*155000, sec*155000, other, sec*41000, sec*8200, sec*40000)), nil
	}
	at := func(n int) map[string]directFlow {
		sec = n
		out := map[string]directFlow{}
		for _, f := range s.sample(context.Background(), time.Unix(int64(1000+n), 0)) {
			if f.app == "Google Chrome" && f.quic {
				continue
			}
			out[f.app+" "+f.remote.String()] = f
		}
		return out
	}

	if at(0); reads != 0 {
		t.Error("read the routing table with no busy socket")
	}
	at(2)
	at(4)
	got := at(6)
	c, ok := got["Google Chrome "+meet]
	if !ok || c.call != callServiceMeet || c.rateIn < 39000 || c.rateIn > 41000 {
		t.Fatalf("after 6 s = %+v, want Chrome's Meet call at 40 kB/s", got)
	}
	if z, ok := got["zoom.us "+zoom]; !ok || z.call != "" {
		t.Errorf("Zoom = %+v", got)
	}
	for k := range got {
		if strings.HasPrefix(k, "WhatsApp") {
			t.Error("an unmatched socket is shown before the match had a fair chance")
		}
		if strings.HasPrefix(k, "em-wall") || strings.HasPrefix(k, "mDNS") {
			t.Errorf("%s shown", k)
		}
	}
	got = at(8)
	w, ok := got["WhatsApp "+netip.Addr{}.String()]
	if !ok || w.remote.IsValid() {
		t.Fatalf("WhatsApp = %+v, want it without an address", got)
	}
	if len(got) != 4 { // the call, the connected :8801 socket, Zoom, WhatsApp
		t.Errorf("got %d flows: %+v", len(got), got)
	}

	// Flows without an address must build, too.
	var conns []directFlow
	for _, f := range got {
		conns = append(conns, f)
	}
	names := map[string]ipc.MapFlowDTO{}
	for _, f := range buildDirectFlows(conns, ipc.MapHopDTO{Role: ipc.MapHopYou}, testLocator(), nil, newDirectGroups(nil)) {
		names[f.GroupName] = f
	}
	if m := names["Meet call"]; m.Call != "meet" || !m.Direct || len(m.Apps) != 1 || m.Apps[0] != "Google Chrome" {
		t.Errorf("call = %+v", m)
	}
	if w := names["WhatsApp"]; len(w.Hosts) != 0 || w.Hops[1].IP != "" || w.RateDown == 0 {
		t.Errorf("WhatsApp = %+v", w)
	}

	// The call ends: gone once the window has passed it.
	frozen := sec
	run := s.run
	s.run = func(ctx context.Context) ([]byte, error) { sec = frozen; return run(ctx) }
	for i := 2; i <= 14; i += 2 {
		got = map[string]directFlow{}
		for _, f := range s.sample(context.Background(), time.Unix(int64(1000+frozen+i), 0)) {
			got[f.app+" "+f.remote.String()] = f
		}
	}
	if _, ok := got["Google Chrome "+meet]; ok {
		t.Errorf("the call is still shown: %+v", got)
	}
}

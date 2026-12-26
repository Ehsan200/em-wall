package main

import (
	"context"
	"net"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ehsan/em-wall/core/ipc"
	"github.com/ehsan/em-wall/core/routing"
	"github.com/ehsan/em-wall/core/rules"
)

func TestCallWatch_MeetRecordsOnlyMediaOutsideTheList(t *testing.T) {
	var logs []string
	w := newCallWatch(func(f string, a ...any) { logs = append(logs, f) })
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	w.now = func() time.Time { return now }

	w.observe(net.ParseIP("74.125.250.129"), "", 19305)              // published range: ignored
	w.observe(net.ParseIP("142.250.82.208"), "142.250.82.208", 3478) // bare address as host: still raw-IP
	w.observe(net.ParseIP("74.125.251.7"), "", 443)                  // not a media port
	w.observe(net.ParseIP("1.2.3.4"), "", 3478)                      // not Google: any STUN server uses 3478
	w.observe(net.ParseIP("2001:4860::1"), "", 19302)                // IPv6 never reaches the proxy
	w.observe(net.ParseIP("198.18.0.5"), "stun.l.google.com", 19302) // named: not Meet's SDP media
	if got := w.snapshot(); len(got) != 0 {
		t.Fatalf("nothing should be recorded, got %+v", got)
	}

	w.observe(net.ParseIP("74.125.251.7"), "", 19305)
	w.observe(net.ParseIP("74.125.251.9"), "", 3478)
	now = now.Add(time.Minute)
	w.observe(net.ParseIP("173.194.10.1"), "", 19302)
	got := w.snapshot()
	if len(got) != 2 {
		t.Fatalf("want two /24s, got %+v", got)
	}
	if got[0].Dest != "173.194.10.0/24" || got[1].Dest != "74.125.251.0/24" {
		t.Errorf("want most recent first, got %+v", got)
	}
	if got[1].Service != "meet" || got[1].Flows != 2 || got[1].Addr != "74.125.251.9:3478" {
		t.Errorf("74.125.251.0/24 record wrong: %+v", got[1])
	}
	if len(logs) != 2 {
		t.Errorf("want one log line per /24, got %d", len(logs))
	}

	now = now.Add(25 * time.Hour)
	if got := w.snapshot(); len(got) != 0 {
		t.Errorf("records past retention must go, got %+v", got)
	}
	var nilWatch *callWatch
	nilWatch.observe(net.ParseIP("74.125.251.7"), "", 19305)
	if s := nilWatch.snapshot(); s == nil || len(s) != 0 {
		t.Error("nil watch must be inert and snapshot to an empty list")
	}
}

func TestCallWatch_TeamsRecordsRelaysAndMediaRangesThroughTheProxy(t *testing.T) {
	var logs []string
	w := newCallWatch(func(f string, a ...any) { logs = append(logs, f) })
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	w.now = func() time.Time { return now }

	w.observe(net.ParseIP("198.18.0.9"), "teams.microsoft.com", 443)        // signaling, not media
	w.observe(net.ParseIP("198.18.0.9"), "config.teams.microsoft.com", 443) // not a relay
	w.observe(net.ParseIP("52.124.0.1"), "", 3478)                          // outside Teams ranges
	if got := w.snapshot(); len(got) != 0 {
		t.Fatalf("nothing should be recorded, got %+v", got)
	}

	fake := net.ParseIP("198.18.0.10")
	w.observe(fake, "gateway-world.az.relay.teams.cloud.microsoft", 3478)
	w.observe(fake, "gateway-world.az.relay.teams.cloud.microsoft", 443) // TCP fallback is media too
	now = now.Add(time.Minute)
	w.observe(fake, "worldaz.relay.teams.microsoft.com", 3479)
	now = now.Add(time.Minute)
	w.observe(net.ParseIP("52.113.4.20"), "", 3480)

	got := w.snapshot()
	if len(got) != 3 {
		t.Fatalf("want three destinations, got %+v", got)
	}
	want := []ipc.CallStrayDTO{
		{Service: "teams", Dest: "52.113.4.0/24", Addr: "52.113.4.20:3480", Flows: 1},
		{Service: "teams", Dest: "worldaz.relay.teams.microsoft.com", Addr: "worldaz.relay.teams.microsoft.com:3479", Flows: 1},
		{Service: "teams", Dest: "gateway-world.az.relay.teams.cloud.microsoft", Addr: "gateway-world.az.relay.teams.cloud.microsoft:443", Flows: 2},
	}
	for i := range want {
		g := got[i]
		g.LastSeen = ""
		if g != want[i] {
			t.Errorf("record %d: got %+v, want %+v", i, g, want[i])
		}
	}
	if len(logs) != 3 {
		t.Errorf("want one log line per destination, got %d", len(logs))
	}
}

type routeRecorder struct {
	mu    sync.Mutex
	calls []string
}

func (r *routeRecorder) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	return nil, nil
}

func activeDests(m *routing.Manager) []string {
	var out []string
	for _, a := range m.Active() {
		out = append(out, a.Host)
	}
	sort.Strings(out)
	return out
}

// A direct rule inside a routed range must take its addresses out of the
// kernel route, and deleting it must put them back.
func TestReconcileIPRoutes_DirectExceptionCarvesAndHeals(t *testing.T) {
	d := newTestDeps(t)
	ctx := context.Background()
	d.router = routing.New(&routeRecorder{})
	d.proxyTun = "utun9"

	addRule(t, d, "74.125.0.0/16", "xray:jojo")
	d.reconcileIPRoutes(ctx)
	if got := activeDests(d.router); strings.Join(got, " ") != "74.125.0.0/16" {
		t.Fatalf("before: got %v", got)
	}

	allow, err := d.store.Add(ctx, rules.Rule{Pattern: "74.125.250.0/24", Action: rules.ActionAllow, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	d.reconcileIPRoutes(ctx)
	got := activeDests(d.router)
	if len(got) != 8 {
		t.Fatalf("want the /16 split into 8 pieces, got %v", got)
	}
	meet := net.ParseIP("74.125.250.10")
	for _, dest := range got {
		if _, n, err := net.ParseCIDR(dest); err == nil && n.Contains(meet) {
			t.Errorf("piece %s still routes the direct range", dest)
		}
		if dest == "74.125.0.0/16" {
			t.Error("the whole /16 is still installed")
		}
	}

	if err := d.store.Delete(ctx, allow.ID); err != nil {
		t.Fatal(err)
	}
	d.reconcileIPRoutes(ctx)
	if got := activeDests(d.router); strings.Join(got, " ") != "74.125.0.0/16" {
		t.Fatalf("after deleting the exception: got %v", got)
	}
}

// A google-meet rule must survive a google-media feed refresh even if the
// feed lists the same prefix and later drops it.
func TestReconcileDynamicGroupRules_LeavesFixedGroupRulesAlone(t *testing.T) {
	d := newTestDeps(t)
	ctx := context.Background()
	addRule(t, d, "74.125.0.0/16", "xray:jojo")
	if _, err := d.store.Add(ctx, rules.Rule{Pattern: "74.125.250.0/24", Action: rules.ActionAllow, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	d.reconcileDynamicGroupRules(ctx, []string{"74.125.0.0/16", "74.125.250.0/24"}, []string{"74.125.0.0/16"})
	r, ok := patternSet(t, d)["74.125.250.0/24"]
	if !ok || r.Action != rules.ActionAllow {
		t.Fatalf("google-meet's direct rule was changed or deleted: %+v ok=%v", r, ok)
	}
}

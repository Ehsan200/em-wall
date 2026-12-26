package main

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/ehsan/em-wall/core/ipc"
	"github.com/ehsan/em-wall/core/rules"
)

func TestCallWatch_MeetRecordsMediaThroughTheProxy(t *testing.T) {
	var logs []string
	w := newCallWatch(func(f string, a ...any) { logs = append(logs, f) })
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	w.now = func() time.Time { return now }
	w.directSince = func(string) (time.Time, bool) { return now.Add(-time.Hour), true }

	w.begin(net.ParseIP("74.125.251.7"), "", 443)                  // not a media port
	w.begin(net.ParseIP("1.2.3.4"), "", 3478)                      // not Google: any STUN server uses 3478
	w.begin(net.ParseIP("2001:4860::1"), "", 19302)                // IPv6 never reaches the proxy
	w.begin(net.ParseIP("198.18.0.5"), "stun.l.google.com", 19302) // named: not Meet's SDP media
	if got := w.snapshot(); len(got) != 0 {
		t.Fatalf("nothing should be recorded, got %+v", got)
	}

	w.begin(net.ParseIP("74.125.251.7"), "", 19305)
	w.begin(net.ParseIP("74.125.251.9"), "74.125.251.9", 3478) // bare address as host: still raw-IP
	now = now.Add(time.Minute)
	w.begin(net.ParseIP("173.194.10.1"), "", 19302)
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
	nilWatch.begin(net.ParseIP("74.125.251.7"), "", 19305)
	if s := nilWatch.snapshot(); s == nil || len(s) != 0 {
		t.Error("nil watch must be inert and snapshot to an empty list")
	}
}

func TestCallWatch_TeamsRecordsRelaysAndMediaRangesThroughTheProxy(t *testing.T) {
	var logs []string
	w := newCallWatch(func(f string, a ...any) { logs = append(logs, f) })
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	w.now = func() time.Time { return now }
	w.directSince = func(string) (time.Time, bool) { return now.Add(-time.Hour), true }

	w.begin(net.ParseIP("198.18.0.9"), "teams.microsoft.com", 443)        // signaling, not media
	w.begin(net.ParseIP("198.18.0.9"), "config.teams.microsoft.com", 443) // not a relay
	w.begin(net.ParseIP("52.124.0.1"), "", 3478)                          // outside Teams ranges
	if got := w.snapshot(); len(got) != 0 {
		t.Fatalf("nothing should be recorded, got %+v", got)
	}

	fake := net.ParseIP("198.18.0.10")
	w.begin(fake, "gateway-world.az.relay.teams.cloud.microsoft", 3478)
	w.begin(fake, "gateway-world.az.relay.teams.cloud.microsoft", 443) // TCP fallback is media too
	now = now.Add(time.Minute)
	w.begin(fake, "worldaz.relay.teams.microsoft.com", 3479)
	now = now.Add(time.Minute)
	w.begin(net.ParseIP("52.113.4.20"), "", 3480)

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

// Media on the proxy is only worth reporting once its service has been going
// direct for a while: before that it is where it should be.
func TestCallWatch_RecordsNothingUntilTheServiceIsDirect(t *testing.T) {
	w := newCallWatch(nil)
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	w.now = func() time.Time { return now }
	meet := net.ParseIP("74.125.250.129")

	w.begin(meet, "", 19305)
	w.directSince = func(string) (time.Time, bool) { return time.Time{}, false }
	w.begin(meet, "", 19305)
	since := now
	w.directSince = func(string) (time.Time, bool) { return since, true }
	w.begin(meet, "", 19305)
	if got := w.snapshot(); len(got) != 0 {
		t.Fatalf("recorded too early: %+v", got)
	}
	now = now.Add(callStrayGrace + time.Second)
	w.begin(meet, "", 19305)
	if got := w.snapshot(); len(got) != 1 {
		t.Fatalf("want the stray, got %+v", got)
	}
}

func TestCallWatch_InCall(t *testing.T) {
	w := newCallWatch(nil)
	endA := w.begin(net.ParseIP("74.125.250.129"), "", 19305)
	endB := w.begin(net.ParseIP("74.125.250.129"), "", 3478)
	w.begin(net.ParseIP("52.113.4.20"), "", 443) // Teams' web endpoint, not a call
	if !w.inCall(callServiceMeet) || w.inCall(callServiceTeams) {
		t.Fatalf("meet %v teams %v, want true false", w.inCall(callServiceMeet), w.inCall(callServiceTeams))
	}
	endA()
	endA() // twice is once
	if !w.inCall(callServiceMeet) {
		t.Fatal("one flow is still open")
	}
	endB()
	if w.inCall(callServiceMeet) {
		t.Fatal("the call ended")
	}
	var nilWatch *callWatch
	if nilWatch.inCall(callServiceMeet) {
		t.Fatal("nil watch is in a call")
	}
}

// A fixed group's rule must survive a dynamic group's feed refresh even if
// the feed lists the same prefix and later drops it.
func TestReconcileDynamicGroupRules_LeavesFixedGroupRulesAlone(t *testing.T) {
	const fixed = "149.154.160.0/20" // telegram
	if _, ok := staticGroupIPPatterns()[fixed]; !ok {
		t.Fatalf("%s is no longer a fixed group's pattern", fixed)
	}
	d := newTestDeps(t)
	ctx := context.Background()
	addRule(t, d, "74.125.0.0/16", "xray:jojo")
	if _, err := d.store.Add(ctx, rules.Rule{Pattern: fixed, Action: rules.ActionAllow, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	d.reconcileDynamicGroupRules(ctx, []string{"74.125.0.0/16", fixed}, []string{"74.125.0.0/16"})
	r, ok := patternSet(t, d)[fixed]
	if !ok || r.Action != rules.ActionAllow {
		t.Fatalf("the fixed group's rule was changed or deleted: %+v ok=%v", r, ok)
	}
}

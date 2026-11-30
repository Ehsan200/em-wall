package main

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/ehsan/em-wall/core/decision"
	"github.com/ehsan/em-wall/core/ipc"
)

func TestMatchLeak(t *testing.T) {
	targets := []leakTarget{
		{prefix: netip.MustParsePrefix("149.154.160.0/20"), kind: ipc.LeakRouteMissing, expect: "utun9"},
		{prefix: netip.MustParsePrefix("149.154.0.0/16"), kind: ipc.LeakNoIPRule, expect: "utun9"},
	}
	ip := netip.MustParseAddr("149.154.167.51")
	if _, ok := matchLeak(targets, directFlow{remote: ip, iface: "utun9"}); ok {
		t.Fatal("a socket leaving by the rule's interface is routed, not a leak")
	}
	got, ok := matchLeak(targets, directFlow{remote: ip, iface: "en0"})
	if !ok || got.kind != ipc.LeakRouteMissing {
		t.Fatalf("en0 socket in an IP rule's range = %+v %v, want route-missing (first target wins)", got, ok)
	}
	if _, ok := matchLeak(targets, directFlow{remote: netip.MustParseAddr("8.8.8.8"), iface: "en0"}); ok {
		t.Fatal("an address outside every range is not a leak")
	}
}

func TestPrefixFromNetRefusesBroad(t *testing.T) {
	if _, ok := prefixFromNet("8.0.0.0/7"); ok {
		t.Error("a /7 is too broad to be one service's")
	}
	if p, ok := prefixFromNet("149.154.167.1/22"); !ok || p.String() != "149.154.164.0/22" {
		t.Errorf("prefixFromNet = %v %v, want masked 149.154.164.0/22", p, ok)
	}
}

func TestLeakWatchScan(t *testing.T) {
	d := &handlerDeps{engine: decision.New(nil)}
	w := newLeakWatch(d)
	now := time.Unix(10000, 0)
	w.now = func() time.Time { return now }
	w.targetsFn = func(context.Context) []leakTarget {
		return []leakTarget{{prefix: netip.MustParsePrefix("149.154.160.0/20"), kind: ipc.LeakNoIPRule,
			groupKey: "telegram", groupName: "Telegram", ruleID: 7, pattern: "*.telegram.org",
			iface: "xrayset:nj", expect: "utun9"}}
	}
	table := `,interface,bytes_in,bytes_out,
Telegram.500,,0,0,
tcp4 10.0.0.2:5000<->149.154.167.51:443,en0,10,10,
tcp4 10.0.0.2:5001<->149.154.167.51:80,en0,10,10,
tcp4 10.0.0.2:5002<->149.154.167.99:443,utun9,10,10,
Safari.600,,0,0,
tcp4 10.0.0.2:5003<->17.1.1.1:443,en0,10,10,
`
	w.sampler.run = func(context.Context) ([]byte, error) { return []byte(table), nil }
	w.sampler.names = func(_ context.Context, pids []int) map[int]string {
		return map[int]string{500: "Telegram", 600: "Safari"}
	}

	res := w.list(context.Background())
	if !res.Active || len(res.Leaks) != 1 {
		t.Fatalf("leaks = %+v, want one (Telegram → .51 over en0; the utun9 socket is routed)", res)
	}
	l := res.Leaks[0]
	if l.App != "Telegram" || l.IP != "149.154.167.51" || l.Conns != 2 || l.Suggest != "149.154.160.0/20" ||
		l.RuleIface != "xrayset:nj" || l.GroupName != "Telegram" {
		t.Fatalf("leak = %+v", l)
	}

	// Gone from the table: kept (0 open) until leakForget, then dropped.
	table = `,interface,bytes_in,bytes_out,
`
	now = now.Add(time.Minute)
	if res := w.list(context.Background()); len(res.Leaks) != 1 || res.Leaks[0].Conns != 0 {
		t.Fatalf("recent leak should stay listed with 0 open: %+v", res.Leaks)
	}
	now = now.Add(leakForget)
	if res := w.list(context.Background()); len(res.Leaks) != 0 {
		t.Fatalf("old leak should be forgotten: %+v", res.Leaks)
	}

	// Blocks-only: route rules are off, nothing can leak.
	table = `,interface,bytes_in,bytes_out,
Telegram.500,,0,0,
tcp4 10.0.0.2:5000<->149.154.167.51:443,en0,10,10,
`
	d.engine.SetMode(decision.ModeBlocksOnly)
	now = now.Add(time.Minute)
	if res := w.list(context.Background()); res.Active || len(res.Leaks) != 0 {
		t.Fatalf("blocks-only: %+v, want inactive and empty", res)
	}
}

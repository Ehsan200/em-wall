package routing

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeRunner struct {
	mu    sync.Mutex
	calls [][]string
	out   []byte
	err   error
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := append([]string{name}, args...)
	f.calls = append(f.calls, c)
	return f.out, f.err
}

func (f *fakeRunner) joinedCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.calls))
	for _, c := range f.calls {
		out = append(out, strings.Join(c, " "))
	}
	return out
}

func TestManager_InstallV4(t *testing.T) {
	r := &fakeRunner{}
	m := New(r)
	ctx := context.Background()
	if err := m.Install(ctx, "1.2.3.4", "utun3", time.Minute, 7); err != nil {
		t.Fatalf("Install: %v", err)
	}
	calls := r.joinedCalls()
	if len(calls) != 1 || !strings.Contains(calls[0], "/sbin/route -n add -host 1.2.3.4 -interface utun3") {
		t.Errorf("unexpected call: %v", calls)
	}
	if strings.Contains(calls[0], "-inet6") {
		t.Errorf("v4 install should not include -inet6: %v", calls[0])
	}
	if got := m.Active(); len(got) != 1 || got[0].Host != "1.2.3.4" || got[0].Interface != "utun3" || got[0].RuleID != 7 {
		t.Errorf("Active() = %+v", got)
	}
}

func TestManager_InstallV6(t *testing.T) {
	r := &fakeRunner{}
	m := New(r)
	if err := m.Install(context.Background(), "2606:4700:4700::1111", "utun3", time.Minute, 0); err != nil {
		t.Fatalf("Install: %v", err)
	}
	calls := r.joinedCalls()
	if !strings.Contains(calls[0], "-inet6") {
		t.Errorf("v6 install should include -inet6: %v", calls[0])
	}
}

func TestManager_RejectsBadIP(t *testing.T) {
	m := New(&fakeRunner{})
	if err := m.Install(context.Background(), "not-an-ip", "utun3", time.Minute, 0); err == nil {
		t.Errorf("expected error for invalid IP")
	}
	if err := m.Install(context.Background(), "1.2.3.4", "", time.Minute, 0); err == nil {
		t.Errorf("expected error for empty interface")
	}
}

func TestManager_ReinstallReplacesRoute(t *testing.T) {
	r := &fakeRunner{}
	m := New(r)
	ctx := context.Background()
	_ = m.Install(ctx, "1.2.3.4", "utun3", time.Minute, 1)
	_ = m.Install(ctx, "1.2.3.4", "utun9", time.Minute, 1)
	calls := r.joinedCalls()
	// expect: add utun3, delete, add utun9
	if len(calls) != 3 {
		t.Fatalf("expected 3 calls (add, delete, add), got %d: %v", len(calls), calls)
	}
	if !strings.Contains(calls[1], "delete") {
		t.Errorf("expected second call to be delete, got %v", calls[1])
	}
	if !strings.Contains(calls[2], "utun9") {
		t.Errorf("expected third call to use utun9, got %v", calls[2])
	}
}

func TestManager_Remove(t *testing.T) {
	r := &fakeRunner{}
	m := New(r)
	ctx := context.Background()
	_ = m.Install(ctx, "1.2.3.4", "utun3", time.Minute, 0)
	_ = m.Remove(ctx, "1.2.3.4")
	if len(m.Active()) != 0 {
		t.Errorf("expected no active routes after Remove")
	}
	if err := m.Remove(ctx, "9.9.9.9"); err != nil {
		t.Errorf("removing unknown host should be no-op, got %v", err)
	}
}

func TestManager_RemoveByRule(t *testing.T) {
	r := &fakeRunner{}
	m := New(r)
	ctx := context.Background()
	_ = m.Install(ctx, "1.2.3.4", "utun3", time.Minute, 1)
	_ = m.Install(ctx, "5.6.7.8", "utun3", time.Minute, 1)
	_ = m.Install(ctx, "9.9.9.9", "utun3", time.Minute, 2)

	if err := m.RemoveByRule(ctx, 1); err != nil {
		t.Fatal(err)
	}
	active := m.Active()
	if len(active) != 1 || active[0].RuleID != 2 {
		t.Errorf("expected only rule 2 to remain, got %+v", active)
	}
}

func TestManager_SweepExpired(t *testing.T) {
	r := &fakeRunner{}
	m := New(r)
	now := time.Now()
	m.now = func() time.Time { return now }
	ctx := context.Background()
	_ = m.Install(ctx, "1.2.3.4", "utun3", time.Second, 0)
	_ = m.Install(ctx, "5.6.7.8", "utun3", time.Hour, 0)

	m.now = func() time.Time { return now.Add(2 * time.Second) }
	n := m.SweepExpired(ctx)
	if n != 1 {
		t.Errorf("SweepExpired = %d, want 1", n)
	}
	active := m.Active()
	if len(active) != 1 || active[0].Host != "5.6.7.8" {
		t.Errorf("expected only 5.6.7.8 to remain, got %+v", active)
	}
}

func TestManager_InstallStatic_Net(t *testing.T) {
	r := &fakeRunner{}
	m := New(r)
	ctx := context.Background()
	if err := m.InstallStatic(ctx, "10.0.0.0/8", "utun3", 5); err != nil {
		t.Fatalf("InstallStatic: %v", err)
	}
	calls := r.joinedCalls()
	if len(calls) != 1 || !strings.Contains(calls[0], "/sbin/route -n add -net 10.0.0.0/8 -interface utun3") {
		t.Errorf("unexpected call: %v", calls)
	}
	// Removal must use -net too.
	if err := m.Remove(ctx, "10.0.0.0/8"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if del := r.joinedCalls()[1]; !strings.Contains(del, "-net 10.0.0.0/8") || !strings.Contains(del, "delete") {
		t.Errorf("expected -net delete, got %v", del)
	}
}

func TestManager_InstallStatic_HostAndCanonicalize(t *testing.T) {
	r := &fakeRunner{}
	m := New(r)
	ctx := context.Background()
	// Single IP → -host; CIDR with host bits set → canonical network.
	if err := m.InstallStatic(ctx, "1.2.3.4", "utun3", 1); err != nil {
		t.Fatal(err)
	}
	if err := m.InstallStatic(ctx, "192.168.5.9/24", "utun3", 2); err != nil {
		t.Fatal(err)
	}
	calls := r.joinedCalls()
	if !strings.Contains(calls[0], "-host 1.2.3.4") {
		t.Errorf("expected -host route, got %v", calls[0])
	}
	if !strings.Contains(calls[1], "-net 192.168.5.0/24") {
		t.Errorf("expected canonicalized -net 192.168.5.0/24, got %v", calls[1])
	}
}

func TestManager_InstallStatic_SurvivesSweep(t *testing.T) {
	r := &fakeRunner{}
	m := New(r)
	now := time.Now()
	m.now = func() time.Time { return now }
	ctx := context.Background()
	_ = m.Install(ctx, "1.2.3.4", "utun3", time.Second, 0) // TTL route
	_ = m.InstallStatic(ctx, "10.0.0.0/8", "utun3", 1)     // static route

	m.now = func() time.Time { return now.Add(time.Hour) }
	if n := m.SweepExpired(ctx); n != 1 {
		t.Errorf("SweepExpired = %d, want 1 (static route must not be swept)", n)
	}
	active := m.Active()
	if len(active) != 1 || active[0].Host != "10.0.0.0/8" {
		t.Errorf("expected static route to remain, got %+v", active)
	}
}

func TestParseNetstat(t *testing.T) {
	sample := `Routing tables

Internet:
Destination        Gateway            Flags               Netif Expire
default            192.168.35.1       UGScg                 en0
127                127.0.0.1          UCS                   lo0
1.1.1.1/32         link#31            UCS                 utun9
192.168.35         link#15            UCS                   en0      !

Internet6:
Destination                             Gateway                         Flags               Netif Expire
default                                 fe80::1%utun9                   UGcg                utun9
::1                                     ::1                             UHL                   lo0
`
	routes := parseNetstat([]byte(sample))
	if len(routes) < 5 {
		t.Fatalf("expected several rows, got %d: %+v", len(routes), routes)
	}

	var sawDefault, sawUtun, sawV6 bool
	for _, r := range routes {
		if r.Family == "inet" && r.Destination == "default" && r.Interface == "en0" {
			sawDefault = true
		}
		if r.Family == "inet" && r.Destination == "1.1.1.1/32" && r.Interface == "utun9" {
			sawUtun = true
		}
		if r.Family == "inet6" && r.Destination == "default" && r.Interface == "utun9" {
			sawV6 = true
		}
	}
	if !sawDefault {
		t.Errorf("did not parse default v4 route via en0")
	}
	if !sawUtun {
		t.Errorf("did not parse 1.1.1.1/32 via utun9")
	}
	if !sawV6 {
		t.Errorf("did not parse v6 default via utun9")
	}
}

func TestManager_Flush(t *testing.T) {
	r := &fakeRunner{}
	m := New(r)
	ctx := context.Background()
	_ = m.Install(ctx, "1.2.3.4", "utun3", time.Hour, 0)
	_ = m.Install(ctx, "5.6.7.8", "utun3", time.Hour, 0)
	m.Flush(ctx)
	if len(m.Active()) != 0 {
		t.Errorf("expected empty after Flush, got %+v", m.Active())
	}
}

// A sync installs what is wanted before removing what isn't, removes only
// static routes, and leaves DNS-path TTL routes alone.
func TestManager_SyncStatic(t *testing.T) {
	r := &fakeRunner{}
	m := New(r)
	ctx := context.Background()
	if err := m.InstallStatic(ctx, "74.125.0.0/16", "utun9", 1); err != nil {
		t.Fatal(err)
	}
	if err := m.InstallStatic(ctx, "9.9.9.9", "utun9", 2); err != nil {
		t.Fatal(err)
	}
	if err := m.Install(ctx, "1.1.1.1", "utun9", time.Minute, 3); err != nil {
		t.Fatal(err)
	}
	r.calls = nil

	err := m.SyncStatic(ctx, []StaticRoute{
		{Dest: "74.125.0.0/17", Iface: "utun9", RuleID: 1},
		{Dest: "74.125.251.0/24", Iface: "utun9", RuleID: 1},
		{Dest: "9.9.9.9", Iface: "utun9", RuleID: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := r.joinedCalls()
	want := []string{
		"/sbin/route -n add -net 74.125.0.0/17 -interface utun9",
		"/sbin/route -n add -net 74.125.251.0/24 -interface utun9",
		"/sbin/route -n add -host 9.9.9.9 -interface utun9",
		"/sbin/route -n delete -net 74.125.0.0/16",
	}
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s\nwant:\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
	hosts := map[string]bool{}
	for _, a := range m.Active() {
		hosts[a.Host] = true
	}
	for _, h := range []string{"74.125.0.0/17", "74.125.251.0/24", "9.9.9.9", "1.1.1.1"} {
		if !hosts[h] {
			t.Errorf("route %s missing after sync: %v", h, hosts)
		}
	}
	if hosts["74.125.0.0/16"] {
		t.Error("old route still tracked")
	}
}

// scriptRunner fails every command containing one of its keys, with the
// output route(8) would print.
type scriptRunner struct {
	fakeRunner
	fail map[string]string
}

func (s *scriptRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	_, _ = s.fakeRunner.Run(ctx, name, args...)
	line := strings.Join(args, " ")
	for k, out := range s.fail {
		if strings.Contains(line, k) {
			return []byte(out), errors.New("exit status 1")
		}
	}
	return nil, nil
}

func tracked(m *Manager) map[string]ActiveRoute {
	out := map[string]ActiveRoute{}
	for _, a := range m.Active() {
		out[a.Host] = a
	}
	return out
}

func TestManager_GatewayRoutes(t *testing.T) {
	r := &fakeRunner{}
	m := New(r)
	ctx := context.Background()
	direct := StaticRoute{Dest: "74.125.250.0/24", Iface: "en0", Gateway: "192.168.1.1"}
	if err := m.SyncStatic(ctx, []StaticRoute{direct}); err != nil {
		t.Fatal(err)
	}
	// Another network: the route moves to the new gateway.
	direct.Gateway = "10.0.0.1"
	if err := m.SyncStatic(ctx, []StaticRoute{direct}); err != nil {
		t.Fatal(err)
	}
	// Tunnel default route: no next hop.
	direct.Iface, direct.Gateway = "utun4", ""
	if err := m.SyncStatic(ctx, []StaticRoute{direct}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"/sbin/route -n add -net 74.125.250.0/24 192.168.1.1",
		"/sbin/route -n delete -net 74.125.250.0/24",
		"/sbin/route -n add -net 74.125.250.0/24 10.0.0.1",
		"/sbin/route -n delete -net 74.125.250.0/24",
		"/sbin/route -n add -net 74.125.250.0/24 -interface utun4",
	}
	if got := strings.Join(r.joinedCalls(), "\n"); got != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
}

// A gateway route never claims a route something else put there, but
// re-adding our own is fine.
func TestManager_GatewayRouteLeavesForeignRoutesAlone(t *testing.T) {
	r := &scriptRunner{fail: map[string]string{"add": "route: writing to routing socket: File exists"}}
	m := New(r)
	ctx := context.Background()
	w := StaticRoute{Dest: "52.112.0.0/14", Iface: "en0", Gateway: "192.168.1.1"}
	if err := m.SyncStatic(ctx, []StaticRoute{w}); err == nil {
		t.Fatal("claimed another program's route")
	}
	if len(m.Active()) != 0 {
		t.Fatalf("tracked a route that isn't ours: %+v", m.Active())
	}
	r.fail = nil
	if err := m.SyncStatic(ctx, []StaticRoute{w}); err != nil {
		t.Fatal(err)
	}
	r.fail = map[string]string{"add": "File exists"}
	if err := m.SyncStatic(ctx, []StaticRoute{w}); err != nil {
		t.Errorf("re-adding our own route: %v", err)
	}
}

// 0.0.0.0/0 is the machine's own default route: adding "succeeds" with File
// exists, and removing it would cut the network.
func TestManager_NeverTouchesTheDefaultRoute(t *testing.T) {
	r := &scriptRunner{fail: map[string]string{"add": "File exists"}}
	m := New(r)
	ctx := context.Background()
	for _, d := range []string{"0.0.0.0/0", "::/0"} {
		if err := m.InstallStatic(ctx, d, "utun9", 1); err == nil {
			t.Errorf("%s accepted", d)
		}
		_ = m.DeleteLeftover(ctx, d)
	}
	m.Flush(ctx)
	if c := r.joinedCalls(); len(c) != 0 {
		t.Errorf("ran %v", c)
	}
}

// When a replacement route won't install, the wider route that still covers
// it stays, so the traffic doesn't fall through to the default route.
func TestManager_SyncStaticKeepsCoverForAFailedRoute(t *testing.T) {
	r := &scriptRunner{}
	m := New(r)
	ctx := context.Background()
	if err := m.InstallStatic(ctx, "10.0.0.0/8", "utun9", 1); err != nil {
		t.Fatal(err)
	}
	r.fail = map[string]string{"add -net 10.1.0.0/16": "route: writing to routing socket: No buffer space available"}
	want := []StaticRoute{{Dest: "10.1.0.0/16", Iface: "utun9", RuleID: 1}}
	if err := m.SyncStatic(ctx, want); err == nil {
		t.Fatal("the failure was swallowed")
	}
	if _, ok := tracked(m)["10.0.0.0/8"]; !ok {
		t.Fatal("dropped the covering route although its replacement failed")
	}
	r.fail = nil
	if err := m.SyncStatic(ctx, want); err != nil {
		t.Fatal(err)
	}
	if got := tracked(m); len(got) != 1 || got["10.1.0.0/16"].Interface != "utun9" {
		t.Fatalf("after the retry: %+v", got)
	}
}

func TestManager_FailedRemoveIsRetried(t *testing.T) {
	r := &scriptRunner{fail: map[string]string{"delete": "route: writing to routing socket: Operation not permitted"}}
	m := New(r)
	ctx := context.Background()
	if err := m.InstallStatic(ctx, "10.0.0.0/8", "utun9", 1); err != nil {
		t.Fatal(err)
	}
	if err := m.SyncStatic(ctx, nil); err == nil {
		t.Fatal("the failure was swallowed")
	}
	if len(m.Active()) != 1 {
		t.Fatal("forgot a route that is still in the kernel")
	}
	r.fail = nil
	if err := m.SyncStatic(ctx, nil); err != nil || len(m.Active()) != 0 {
		t.Fatalf("retry: err=%v active=%v", err, m.Active())
	}
}

package rules

import (
	"math/rand"
	"net"
	"net/netip"
	"reflect"
	"testing"
)

func pfx(t *testing.T, s string) netip.Prefix {
	t.Helper()
	p, err := netip.ParsePrefix(s)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func strs(ps []netip.Prefix) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.String()
	}
	return out
}

func TestSubtractPrefixes_OneHole(t *testing.T) {
	got := strs(SubtractPrefixes(pfx(t, "74.125.0.0/16"), []netip.Prefix{pfx(t, "74.125.250.0/24")}))
	want := []string{
		"74.125.0.0/17", "74.125.128.0/18", "74.125.192.0/19", "74.125.224.0/20",
		"74.125.240.0/21", "74.125.248.0/23", "74.125.251.0/24", "74.125.252.0/22",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

func TestSubtractPrefixes_EdgeCases(t *testing.T) {
	base := pfx(t, "10.0.0.0/8")
	if got := SubtractPrefixes(base, nil); !reflect.DeepEqual(strs(got), []string{"10.0.0.0/8"}) {
		t.Errorf("no holes: got %v", got)
	}
	if got := SubtractPrefixes(base, []netip.Prefix{pfx(t, "0.0.0.0/0")}); len(got) != 0 {
		t.Errorf("covering hole must leave nothing, got %v", got)
	}
	if got := SubtractPrefixes(base, []netip.Prefix{pfx(t, "11.0.0.0/8"), pfx(t, "2001:db8::/32")}); !reflect.DeepEqual(strs(got), []string{"10.0.0.0/8"}) {
		t.Errorf("outside and other-family holes must be ignored, got %v", got)
	}
	got := SubtractPrefixes(pfx(t, "2001:db8::/32"), []netip.Prefix{pfx(t, "2001:db8:8000::/33")})
	if !reflect.DeepEqual(strs(got), []string{"2001:db8::/33"}) {
		t.Errorf("v6: got %v", got)
	}
}

// Brute force over a small network: the pieces must cover exactly the base
// minus the holes, without overlapping.
func TestSubtractPrefixes_ExactCover(t *testing.T) {
	base := pfx(t, "192.168.0.0/22") // 1024 addresses
	holes := []netip.Prefix{pfx(t, "192.168.1.0/25"), pfx(t, "192.168.2.7/32"), pfx(t, "192.168.3.128/26"), pfx(t, "192.168.1.64/26")}
	pieces := SubtractPrefixes(base, holes)
	for a := base.Addr(); base.Contains(a); a = a.Next() {
		inHole := false
		for _, h := range holes {
			inHole = inHole || h.Contains(a)
		}
		n := 0
		for _, p := range pieces {
			if p.Contains(a) {
				n++
			}
		}
		if inHole && n != 0 {
			t.Fatalf("%s is in a hole but covered %d times", a, n)
		}
		if !inHole && n != 1 {
			t.Fatalf("%s must be covered exactly once, got %d", a, n)
		}
	}
}

func TestRoutePlan_NoAllowKeepsPatternAsWritten(t *testing.T) {
	plan := RoutePlan([]Rule{
		{ID: 1, Pattern: "74.125.0.0/16", Action: ActionRoute, Interface: "xray:a", Enabled: true},
		{ID: 2, Pattern: "1.2.3.4", Action: ActionRoute, Interface: "xray:a", Enabled: true},
		{ID: 3, Pattern: "*.google.com", Action: ActionRoute, Interface: "xray:a", Enabled: true},
		{ID: 4, Pattern: "9.9.9.0/24", Action: ActionRoute, Interface: "xray:a", Enabled: false},
	})
	want := map[int64][]StaticRoute{
		1: {{Dest: "74.125.0.0/16", RuleID: 1}},
		2: {{Dest: "1.2.3.4", RuleID: 2}},
	}
	if !reflect.DeepEqual(plan, want) {
		t.Fatalf("got %v want %v", plan, want)
	}
}

func TestRoutePlan_AllowCarvesHole(t *testing.T) {
	plan := RoutePlan([]Rule{
		{ID: 1, Pattern: "74.125.0.0/16", Action: ActionRoute, Interface: "xray:a", Enabled: true},
		{ID: 2, Pattern: "74.125.250.0/24", Action: ActionAllow, Enabled: true},
		{ID: 3, Pattern: "74.125.247.128/32", Action: ActionAllow, Enabled: true},
		{ID: 4, Pattern: "8.8.8.0/24", Action: ActionAllow, Enabled: true},     // outside: no effect
		{ID: 5, Pattern: "74.125.1.0/24", Action: ActionAllow, Enabled: false}, // disabled: no effect
		{ID: 6, Pattern: "74.125.2.0/24", Action: ActionBlock, Enabled: true},  // block: no carve
	})
	var got []string
	for _, r := range plan[1] {
		if r.RuleID != 1 {
			t.Errorf("piece %s has rule %d", r.Dest, r.RuleID)
		}
		got = append(got, r.Dest)
	}
	for _, d := range got {
		p, _ := rulePrefix(d)
		if p.Contains(netip.MustParseAddr("74.125.250.10")) || p.Contains(netip.MustParseAddr("74.125.247.128")) {
			t.Errorf("piece %s still carries a direct exception", d)
		}
	}
	if len(plan) != 1 {
		t.Errorf("only route rules get routes, got %v", plan)
	}
}

func TestRoutePlan_HostPieceIsHostRoute(t *testing.T) {
	plan := RoutePlan([]Rule{
		{ID: 1, Pattern: "10.0.0.0/31", Action: ActionRoute, Interface: "utun3", Enabled: true},
		{ID: 2, Pattern: "10.0.0.1", Action: ActionAllow, Enabled: true},
	})
	if want := []StaticRoute{{Dest: "10.0.0.0", RuleID: 1}}; !reflect.DeepEqual(plan[1], want) {
		t.Fatalf("got %v want %v", plan[1], want)
	}
}

func TestRoutePlan_AllowCoveringRouteLeavesNoRoute(t *testing.T) {
	plan := RoutePlan([]Rule{
		{ID: 5, Pattern: "10.1.0.0/16", Action: ActionRoute, Interface: "xray:a", Enabled: true},
		{ID: 6, Pattern: "10.0.0.0/8", Action: ActionAllow, Enabled: true},
	})
	// The broader allow loses to the narrower route, so the route stays.
	if want := []StaticRoute{{Dest: "10.1.0.0/16", RuleID: 5}}; !reflect.DeepEqual(plan[5], want) {
		t.Fatalf("got %v want %v", plan[5], want)
	}
}

// The kernel's longest-prefix match over the planned routes must agree with
// MostSpecificIP for every address: routed where the engine says route,
// default route where it says allow.
func TestRoutePlan_AgreesWithEngine(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	rs := []Rule{
		{ID: 1, Pattern: "100.64.0.0/16", Action: ActionRoute, Interface: "xray:a", Enabled: true},
		{ID: 2, Pattern: "100.64.8.0/21", Action: ActionAllow, Enabled: true},
		{ID: 3, Pattern: "100.64.10.0/24", Action: ActionRoute, Interface: "xray:b", Enabled: true},
		{ID: 4, Pattern: "100.64.10.128/25", Action: ActionAllow, Enabled: true},
		{ID: 5, Pattern: "100.64.200.0/22", Action: ActionRoute, Interface: "xray:c", Enabled: true},
		{ID: 6, Pattern: "100.64.201.5", Action: ActionAllow, Enabled: true},
		{ID: 7, Pattern: "100.64.40.0/24", Action: ActionBlock, Enabled: true},
	}
	plan := RoutePlan(rs)
	seen := map[string]int64{}
	for id, list := range plan {
		for _, r := range list {
			if other, dup := seen[r.Dest]; dup {
				t.Fatalf("rules %d and %d both want route %s; the kernel keeps one", other, id, r.Dest)
			}
			seen[r.Dest] = id
		}
	}
	type kroute struct {
		p    netip.Prefix
		rule int64
	}
	var table []kroute
	for _, list := range plan {
		for _, r := range list {
			p, ok := rulePrefix(r.Dest)
			if !ok {
				t.Fatalf("bad dest %q", r.Dest)
			}
			table = append(table, kroute{p, r.RuleID})
		}
	}
	for i := 0; i < 20000; i++ {
		a := netip.AddrFrom4([4]byte{100, 64, byte(rng.Intn(256)), byte(rng.Intn(256))})
		best, bestBits := int64(0), -1
		for _, k := range table {
			if k.p.Contains(a) && k.p.Bits() > bestBits {
				best, bestBits = k.rule, k.p.Bits()
			}
		}
		var want int64
		if r := MostSpecificIP(rs, net.IP(a.AsSlice())); r != nil && r.Action == ActionRoute {
			want = r.ID
		}
		if r := MostSpecificIP(rs, net.IP(a.AsSlice())); r != nil && r.Action == ActionBlock {
			// A block inside a routed range still reaches the netstack
			// (which drops it); only its enclosing route matters here.
			continue
		}
		if best != want {
			t.Fatalf("%s: kernel picks rule %d, engine wants %d", a, best, want)
		}
	}
}

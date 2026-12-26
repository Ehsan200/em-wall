package rules

import (
	"math/rand"
	"net"
	"net/netip"
	"reflect"
	"testing"
)

func planOf(rs []Rule, direct ...string) map[string]PlannedRoute {
	var ds []netip.Prefix
	for _, d := range direct {
		ds = append(ds, netip.MustParsePrefix(d))
	}
	out := map[string]PlannedRoute{}
	for _, p := range RoutePlan(rs, ds) {
		out[p.Dest] = p
	}
	return out
}

func TestRoutePlan_OnlyRouteRulesNeedRoutesOutsideARoutedRange(t *testing.T) {
	got := planOf([]Rule{
		{ID: 1, Pattern: "10.0.0.0/8", Action: ActionRoute, Interface: "utun4", Enabled: true},
		{ID: 2, Pattern: "1.2.3.4", Action: ActionRoute, Interface: "xray:a", Enabled: true},
		{ID: 3, Pattern: "9.9.9.0/24", Action: ActionAllow, Enabled: true},
		{ID: 4, Pattern: "8.8.8.8", Action: ActionBlock, Enabled: true},
		{ID: 5, Pattern: "11.0.0.0/8", Action: ActionRoute, Interface: "utun4"}, // disabled
		{ID: 6, Pattern: "*.example.com", Action: ActionRoute, Interface: "utun4", Enabled: true},
	})
	want := map[string]PlannedRoute{
		"10.0.0.0/8": {Dest: "10.0.0.0/8", RuleID: 1},
		"1.2.3.4":    {Dest: "1.2.3.4", RuleID: 2},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// The range around an exception stays one route, as written.
func TestRoutePlan_NestedAllowAndBlockGetTheirOwnRoute(t *testing.T) {
	got := planOf([]Rule{
		{ID: 1, Pattern: "74.125.0.0/16", Action: ActionRoute, Interface: "xray:a", Enabled: true},
		{ID: 2, Pattern: "74.125.250.0/24", Action: ActionAllow, Enabled: true},
		{ID: 3, Pattern: "74.125.250.7", Action: ActionBlock, Enabled: true},
	})
	want := map[string]PlannedRoute{
		"74.125.0.0/16":   {Dest: "74.125.0.0/16", RuleID: 1},
		"74.125.250.0/24": {Dest: "74.125.250.0/24", RuleID: 2, Via: ViaDirect},
		"74.125.250.7":    {Dest: "74.125.250.7", RuleID: 3, Via: ViaDrop},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestRoutePlan_DirectRanges(t *testing.T) {
	rs := []Rule{
		{ID: 1, Pattern: "74.125.0.0/16", Action: ActionRoute, Interface: "xray:a", Enabled: true},
		{ID: 2, Pattern: "52.114.0.0/16", Action: ActionRoute, Interface: "xray:a", Enabled: true},
		{ID: 3, Pattern: "142.250.82.0/24", Action: ActionBlock, Enabled: true},
		{ID: 4, Pattern: "142.250.0.0/15", Action: ActionRoute, Interface: "xray:a", Enabled: true},
	}
	got := planOf(rs, "74.125.250.0/24", "52.112.0.0/14", "142.250.82.0/24")
	want := map[string]PlannedRoute{
		"74.125.0.0/16":   {Dest: "74.125.0.0/16", RuleID: 1},
		"74.125.250.0/24": {Dest: "74.125.250.0/24", Via: ViaDirect},
		// Narrower than the direct range: it would win in the kernel, so it
		// goes direct itself. The range around it is not routed by anything.
		"52.114.0.0/16": {Dest: "52.114.0.0/16", RuleID: 2, Via: ViaDirect},
		// A block on exactly the direct range still blocks.
		"142.250.82.0/24": {Dest: "142.250.82.0/24", RuleID: 3, Via: ViaDrop},
		"142.250.0.0/15":  {Dest: "142.250.0.0/15", RuleID: 4},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if len(planOf(rs[1:2], "74.125.250.0/24")) != 1 {
		t.Error("a direct range nothing routes needs no route")
	}
}

// The kernel's longest-prefix match over the planned routes must agree with
// MostSpecificIP for every address: the rule's interface where the engine
// says route, the netstack where it blocks inside a routed range, and the
// machine's own connection everywhere else.
func TestRoutePlan_AgreesWithEngine(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	actions := []Action{ActionRoute, ActionRoute, ActionAllow, ActionBlock}
	for trial := 0; trial < 60; trial++ {
		var rs []Rule
		for id := int64(1); id <= 14; id++ {
			a := netip.AddrFrom4([4]byte{100, 64, byte(rng.Intn(4)), byte(rng.Intn(256))})
			p := netip.PrefixFrom(a, 14+rng.Intn(19)).Masked()
			rs = append(rs, Rule{ID: id, Pattern: p.String(), Action: actions[rng.Intn(len(actions))], Enabled: rng.Intn(6) > 0})
		}
		type kroute struct {
			p netip.Prefix
			r PlannedRoute
		}
		var table []kroute
		seen := map[string]bool{}
		for _, r := range RoutePlan(rs, nil) {
			if seen[r.Dest] {
				t.Fatalf("two routes for %s; the kernel keeps one", r.Dest)
			}
			seen[r.Dest] = true
			p, ok := rulePrefix(r.Dest)
			if !ok {
				t.Fatalf("bad dest %q", r.Dest)
			}
			table = append(table, kroute{p, r})
		}
		for i := 0; i < 400; i++ {
			a := netip.AddrFrom4([4]byte{100, 64, byte(rng.Intn(4)), byte(rng.Intn(256))})
			got, bits := PlannedRoute{Via: ViaDirect}, -1 // the default route
			for _, k := range table {
				if k.p.Contains(a) && k.p.Bits() > bits {
					got, bits = k.r, k.p.Bits()
				}
			}
			r := MostSpecificIP(rs, net.IP(a.AsSlice()))
			switch {
			case r != nil && r.Action == ActionRoute:
				if got.Via != ViaRule || got.RuleID != r.ID {
					t.Fatalf("%s: kernel %+v, engine routes by rule %d (%+v)", a, got, r.ID, rs)
				}
			case r != nil && r.Action == ActionBlock:
				if bits >= 0 && got.Via != ViaDrop {
					t.Fatalf("%s: kernel %+v, engine blocks by rule %d (%+v)", a, got, r.ID, rs)
				}
			default:
				if got.Via != ViaDirect {
					t.Fatalf("%s: kernel %+v, engine leaves it direct (%+v)", a, got, rs)
				}
			}
		}
	}
}

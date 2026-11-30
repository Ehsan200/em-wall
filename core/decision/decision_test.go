package decision

import (
	"context"
	"net"
	"testing"

	"github.com/ehsan/em-wall/core/rules"
)

type staticSource struct{ list []rules.Rule }

func (s staticSource) List(_ context.Context) ([]rules.Rule, error) { return s.list, nil }

func TestEngine_Decide(t *testing.T) {
	src := staticSource{list: []rules.Rule{
		{ID: 1, Pattern: "*.y.com", Action: rules.ActionBlock, Enabled: true},
		{ID: 2, Pattern: "safe.y.com", Action: rules.ActionAllow, Interface: "", Enabled: true},
		{ID: 3, Pattern: "*.work.com", Action: rules.ActionRoute, Interface: "utun3", Enabled: true},
	}}
	e := New(src)
	if err := e.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name        string
		wantOutcome Outcome
		wantIface   string
		wantRuleID  int64
	}{
		{"unrelated.com", OutcomeAllow, "", 0},
		{"a.y.com", OutcomeBlock, "", 1},
		{"y.com", OutcomeBlock, "", 1},
		{"safe.y.com", OutcomeAllow, "", 2},
		{"a.work.com", OutcomeRoute, "utun3", 3},
		{"work.com", OutcomeRoute, "utun3", 3},
	}
	for _, tc := range cases {
		got := e.Decide(tc.name)
		if got.Outcome != tc.wantOutcome || got.Interface != tc.wantIface || got.RuleID != tc.wantRuleID {
			t.Errorf("Decide(%q) = %+v, want outcome=%v iface=%q rule=%d",
				tc.name, got, tc.wantOutcome, tc.wantIface, tc.wantRuleID)
		}
	}
}

func TestEngine_DecideIP(t *testing.T) {
	src := staticSource{list: []rules.Rule{
		{ID: 1, Pattern: "10.0.0.0/8", Action: rules.ActionRoute, Interface: "proxy:work", Enabled: true},
		{ID: 2, Pattern: "10.1.2.3", Action: rules.ActionBlock, Enabled: true},
		{ID: 3, Pattern: "*.y.com", Action: rules.ActionRoute, Interface: "utun3", Enabled: true},
	}}
	e := New(src)
	if err := e.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		ip          string
		wantOutcome Outcome
		wantIface   string
		wantRuleID  int64
	}{
		{"10.5.5.5", OutcomeRoute, "proxy:work", 1},
		{"10.1.2.3", OutcomeBlock, "", 2}, // exact host rule wins over /8
		{"8.8.8.8", OutcomeAllow, "", 0},
	}
	for _, tc := range cases {
		got := e.DecideIP(net.ParseIP(tc.ip))
		if got.Outcome != tc.wantOutcome || got.Interface != tc.wantIface || got.RuleID != tc.wantRuleID {
			t.Errorf("DecideIP(%q) = %+v, want outcome=%v iface=%q rule=%d",
				tc.ip, got, tc.wantOutcome, tc.wantIface, tc.wantRuleID)
		}
	}
}

func TestEngine_EmptyCache(t *testing.T) {
	e := New(staticSource{})
	d := e.Decide("anything.com")
	if d.Outcome != OutcomeAllow {
		t.Errorf("uninitialized engine should default to allow, got %v", d.Outcome)
	}
}

func TestEngine_ReloadPicksUpChanges(t *testing.T) {
	src := &mutableSource{list: []rules.Rule{
		{ID: 1, Pattern: "*.y.com", Action: rules.ActionBlock, Enabled: true},
	}}
	e := New(src)
	_ = e.Reload(context.Background())
	if e.Decide("a.y.com").Outcome != OutcomeBlock {
		t.Fatalf("expected block before change")
	}
	src.list = nil
	_ = e.Reload(context.Background())
	if e.Decide("a.y.com").Outcome != OutcomeAllow {
		t.Errorf("expected allow after rules cleared")
	}
}

type mutableSource struct{ list []rules.Rule }

func (m *mutableSource) List(_ context.Context) ([]rules.Rule, error) { return m.list, nil }

// staticExpander is a fixed rewrite map standing in for *xray.Store.
type staticExpander map[string]string

func (s staticExpander) Expansions(context.Context) (map[string]string, error) {
	return s, nil
}

// A rule bound to an indirect interface must come out of Decide already
// resolved, so no downstream consumer needs to know sets exist.
func TestReloadExpandsIndirectInterface(t *testing.T) {
	src := staticSource{list: []rules.Rule{
		{ID: 1, Pattern: "a.com", Action: rules.ActionRoute, Interface: "xrayset:iproute", Enabled: true},
		{ID: 2, Pattern: "b.com", Action: rules.ActionRoute, Interface: "utun4", Enabled: true},
		{ID: 3, Pattern: "c.com", Action: rules.ActionRoute, Interface: "xrayset:gone", Enabled: true},
	}}
	e := New(src)
	e.SetExpander(staticExpander{"xrayset:iproute": "xray:a,b"})
	if err := e.Reload(context.Background()); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	if got := e.Decide("a.com").Interface; got != "xray:a,b" {
		t.Errorf("set-bound rule iface = %q, want %q", got, "xray:a,b")
	}
	if got := e.Decide("b.com").Interface; got != "utun4" {
		t.Errorf("literal iface rewritten to %q", got)
	}
	// Unresolved set keeps its raw ref: nothing downstream matches it, so
	// the rule fails closed instead of falling back to the default route.
	if got := e.Decide("c.com").Interface; got != "xrayset:gone" {
		t.Errorf("unresolved set iface = %q, want the raw ref", got)
	}
}

func TestEngine_Modes(t *testing.T) {
	src := staticSource{list: []rules.Rule{
		{ID: 1, Pattern: "*.y.com", Action: rules.ActionBlock, Enabled: true},
		{ID: 2, Pattern: "*.work.com", Action: rules.ActionRoute, Interface: "proxy:p", Enabled: true},
		{ID: 3, Pattern: "10.0.0.0/8", Action: rules.ActionRoute, Interface: "proxy:p", Enabled: true},
		{ID: 4, Pattern: "10.9.9.9", Action: rules.ActionBlock, Enabled: true},
	}}
	e := New(src)
	if err := e.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	plain := Decision{Outcome: OutcomeAllow}

	e.SetMode(ModeBlocksOnly)
	if got := e.Decide("a.y.com"); got.Outcome != OutcomeBlock {
		t.Errorf("blocks-only: block rule = %+v, want block", got)
	}
	if got := e.Decide("a.work.com"); got != plain {
		t.Errorf("blocks-only: route rule = %+v, want plain allow", got)
	}
	if got := e.DecideIP(net.ParseIP("10.1.1.1")); got != plain {
		t.Errorf("blocks-only: IP route = %+v, want plain allow", got)
	}
	if got := e.DecideIP(net.ParseIP("10.9.9.9")); got.Outcome != OutcomeBlock {
		t.Errorf("blocks-only: IP block = %+v, want block", got)
	}

	e.SetMode(ModeOff)
	for _, n := range []string{"a.y.com", "a.work.com"} {
		if got := e.Decide(n); got != plain {
			t.Errorf("off: Decide(%q) = %+v, want plain allow", n, got)
		}
	}
	if got := e.DecideIP(net.ParseIP("10.9.9.9")); got != plain {
		t.Errorf("off: DecideIP = %+v, want plain allow", got)
	}

	e.SetMode(ModeOn)
	if got := e.Decide("a.work.com"); got.Outcome != OutcomeRoute {
		t.Errorf("on: Decide = %+v, want route", got)
	}
}

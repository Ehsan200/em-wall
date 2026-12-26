package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/ehsan/em-wall/core/challenge"
	"github.com/ehsan/em-wall/core/ipc"
	"github.com/ehsan/em-wall/core/rules"
)

// challengeRig is a watch over a real store + engine whose probe answers
// from a fixed table (host → provider key) and counts calls.
type challengeRig struct {
	t *testing.T
	d *handlerDeps
	w *challengeWatch

	mu     sync.Mutex
	probed map[string]int
	ifaces map[string]string
}

func newChallengeRig(t *testing.T, answers map[string]string) *challengeRig {
	t.Helper()
	rig := &challengeRig{t: t, d: newTestDeps(t), probed: map[string]int{}, ifaces: map[string]string{}}
	rig.w = newChallengeWatch()
	rig.w.d = rig.d
	rig.w.probeFn = func(_ context.Context, host, iface string) (string, error) {
		rig.mu.Lock()
		defer rig.mu.Unlock()
		rig.probed[host]++
		rig.ifaces[host] = iface
		return answers[host], nil
	}
	return rig
}

func (rig *challengeRig) rule(pattern string, action rules.Action, iface string) rules.Rule {
	rig.t.Helper()
	r, err := rig.d.store.Add(context.Background(), rules.Rule{Pattern: pattern, Action: action, Interface: iface, Enabled: true})
	if err != nil {
		rig.t.Fatalf("add %s: %v", pattern, err)
	}
	if err := rig.d.engine.Reload(context.Background()); err != nil {
		rig.t.Fatal(err)
	}
	return r
}

// visit notes names as the DNS proxy would and runs one probe round to
// completion.
func (rig *challengeRig) visit(names ...string) {
	rig.t.Helper()
	for _, n := range names {
		rig.w.note(n)
	}
	rig.w.scan(context.Background())
	deadline := time.Now().Add(2 * time.Second)
	for {
		rig.w.mu.Lock()
		busy := rig.w.probing
		rig.w.mu.Unlock()
		if !busy {
			return
		}
		if time.Now().After(deadline) {
			rig.t.Fatal("probe batch never finished")
		}
		time.Sleep(time.Millisecond)
	}
}

func (rig *challengeRig) splits() []ipc.ChallengeSplitDTO {
	rig.w.mu.Lock()
	rig.w.cached = nil
	rig.w.mu.Unlock()
	return rig.w.list(context.Background()).Splits
}

func (rig *challengeRig) patterns() map[string]rules.Rule {
	rig.t.Helper()
	return patternSet(rig.t, rig.d)
}

func TestChallengeSplitFoundAndFixedOnSiteSide(t *testing.T) {
	ctx := context.Background()
	rig := newChallengeRig(t, map[string]string{"sandbox.taamir.ae": challenge.Cloudflare})
	site := rig.rule("*.taamir.ae", rules.ActionRoute, "utun7")
	rig.rule("challenges.cloudflare.com", rules.ActionRoute, "utun8")
	rig.rule("stun.cloudflare.com", rules.ActionRoute, "utun8")

	rig.visit("Sandbox.Taamir.ae.", "dev-api.taamir.ae", "challenges.cloudflare.com")
	if rig.probed["challenges.cloudflare.com"] != 0 {
		t.Error("a challenge host was probed as a site")
	}
	if rig.ifaces["sandbox.taamir.ae"] != "utun7" {
		t.Errorf("probed through %q, want the site's own exit utun7", rig.ifaces["sandbox.taamir.ae"])
	}

	got := rig.splits()
	if len(got) != 1 {
		t.Fatalf("splits = %+v, want one", got)
	}
	s := got[0]
	if s.RuleID != site.ID || s.RuleIface != "utun7" || s.Provider != challenge.Cloudflare ||
		len(s.Hosts) != 1 || s.Hosts[0] != "sandbox.taamir.ae" || len(s.Challenges) != 2 {
		t.Fatalf("split = %+v", s)
	}
	if s.Challenges[0].Host != "challenges.cloudflare.com" || s.Challenges[0].RuleIface != "utun8" {
		t.Errorf("challenge host = %+v", s.Challenges[0])
	}
	if n := rig.w.count(ctx); n != 1 {
		t.Errorf("count = %d, want 1", n)
	}

	res, err := rig.w.fix(ctx, ipc.ChallengesFixParams{RuleID: site.ID, Provider: challenge.Cloudflare, Side: ipc.ChallengeFixSite})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changed) != 1 || res.Changed[0].Interface != "utun8" || res.Changed[0].Action != "route" {
		t.Fatalf("changed = %+v", res.Changed)
	}
	if got := rig.splits(); len(got) != 0 {
		t.Errorf("split survived the fix: %+v", got)
	}
}

func TestChallengeSiteFixRefusedWhenChallengeHostsDisagree(t *testing.T) {
	ctx := context.Background()
	rig := newChallengeRig(t, map[string]string{"sandbox.taamir.ae": challenge.Cloudflare})
	site := rig.rule("*.taamir.ae", rules.ActionRoute, "utun7")
	rig.rule("challenges.cloudflare.com", rules.ActionRoute, "utun8")
	// stun.cloudflare.com has no rule: it goes direct.
	rig.visit("sandbox.taamir.ae")
	if _, err := rig.w.fix(ctx, ipc.ChallengesFixParams{RuleID: site.ID, Provider: challenge.Cloudflare, Side: ipc.ChallengeFixSite}); err == nil {
		t.Fatal("site moved although the challenge hosts leave by different exits")
	}
	if r := rig.patterns()["*.taamir.ae"]; r.Interface != "utun7" {
		t.Errorf("site rule changed by a refused fix: %+v", r)
	}
}

func TestChallengeFixOnChallengeSideLeavesBroadRuleAlone(t *testing.T) {
	ctx := context.Background()
	rig := newChallengeRig(t, map[string]string{"sandbox.taamir.ae": challenge.Cloudflare})
	site := rig.rule("*.taamir.ae", rules.ActionRoute, "utun7")
	broad := rig.rule("*.cloudflare.com", rules.ActionRoute, "utun8")
	rig.visit("sandbox.taamir.ae")
	if len(rig.splits()) != 1 {
		t.Fatal("split not found")
	}

	if _, err := rig.w.fix(ctx, ipc.ChallengesFixParams{RuleID: site.ID, Provider: challenge.Cloudflare, Side: ipc.ChallengeFixChallenge}); err != nil {
		t.Fatal(err)
	}
	ps := rig.patterns()
	for _, h := range []string{"challenges.cloudflare.com", "stun.cloudflare.com"} {
		if r, ok := ps[h]; !ok || r.Interface != "utun7" || r.Action != rules.ActionRoute || !r.Enabled {
			t.Errorf("%s = %+v, %v; want its own rule via utun7", h, r, ok)
		}
	}
	if r := ps["*.cloudflare.com"]; r.ID != broad.ID || r.Interface != "utun8" {
		t.Errorf("broad rule changed: %+v", r)
	}
	if got := rig.splits(); len(got) != 0 {
		t.Errorf("split survived the fix: %+v", got)
	}
}

func TestChallengeFixEditsRulesInsideThePattern(t *testing.T) {
	ctx := context.Background()
	rig := newChallengeRig(t, map[string]string{"id.atlassian.com": challenge.AWSWAF})
	site := rig.rule("*.atlassian.com", rules.ActionRoute, "utun7")
	inner := rig.rule("*.token.awswaf.com", rules.ActionBlock, "")
	rig.visit("id.atlassian.com")

	got := rig.splits()
	if len(got) != 1 || got[0].Provider != challenge.AWSWAF {
		t.Fatalf("splits = %+v", got)
	}
	blocked := false
	for _, c := range got[0].Challenges {
		blocked = blocked || (c.Host == "token.awswaf.com" && c.Blocked)
	}
	if !blocked {
		t.Errorf("blocked token host not reported: %+v", got[0].Challenges)
	}
	// Site side can't work: the challenge's own host is blocked.
	if _, err := rig.w.fix(ctx, ipc.ChallengesFixParams{RuleID: site.ID, Provider: challenge.AWSWAF, Side: ipc.ChallengeFixSite}); err == nil {
		t.Error("site-side fix onto a blocked challenge host accepted")
	}

	if _, err := rig.w.fix(ctx, ipc.ChallengesFixParams{RuleID: site.ID, Provider: challenge.AWSWAF, Side: ipc.ChallengeFixChallenge}); err != nil {
		t.Fatal(err)
	}
	ps := rig.patterns()
	if r := ps["*.token.awswaf.com"]; r.ID != inner.ID || r.Action != rules.ActionRoute || r.Interface != "utun7" {
		t.Errorf("inner rule = %+v, want it moved to utun7", r)
	}
	if r, ok := ps["*.awswaf.com"]; !ok || r.Interface != "utun7" {
		t.Errorf("*.awswaf.com = %+v, %v; want added via utun7", r, ok)
	}
	if got := rig.splits(); len(got) != 0 {
		t.Errorf("split survived the fix: %+v", got)
	}
}

func TestChallengeFixForDirectSiteAddsDirectExceptions(t *testing.T) {
	ctx := context.Background()
	rig := newChallengeRig(t, map[string]string{"shop.example.com": challenge.Cloudflare})
	site := rig.rule("shop.example.com", rules.ActionAllow, "")
	rig.rule("*.cloudflare.com", rules.ActionRoute, "utun8")
	rig.visit("shop.example.com")
	if got := rig.splits(); len(got) != 1 || got[0].RuleIface != "" {
		t.Fatalf("splits = %+v", got)
	}
	if _, err := rig.w.fix(ctx, ipc.ChallengesFixParams{RuleID: site.ID, Provider: challenge.Cloudflare, Side: ipc.ChallengeFixChallenge}); err != nil {
		t.Fatal(err)
	}
	ps := rig.patterns()
	if r := ps["challenges.cloudflare.com"]; r.Action != rules.ActionAllow || r.Interface != "" {
		t.Errorf("challenges.cloudflare.com = %+v, want a direct rule", r)
	}
	if got := rig.splits(); len(got) != 0 {
		t.Errorf("split survived the fix: %+v", got)
	}
}

func TestChallengeProbeSchedule(t *testing.T) {
	rig := newChallengeRig(t, map[string]string{})
	rig.rule("*.routed.com", rules.ActionRoute, "utun7")
	rig.rule("blocked.com", rules.ActionBlock, "")
	rig.visit("a.routed.com", "blocked.com", "norule.org", "10.0.0.1", "printer.local")
	if len(rig.probed) != 1 || rig.probed["a.routed.com"] != 1 {
		t.Fatalf("probed = %v, want only the routed name", rig.probed)
	}
	// A fresh verdict isn't probed again…
	rig.visit("a.routed.com")
	if rig.probed["a.routed.com"] != 1 {
		t.Errorf("re-probed a fresh verdict")
	}
	// …until it ages out.
	later := time.Now().Add(challengeMissTTL + time.Minute)
	rig.w.now = func() time.Time { return later }
	rig.visit("a.routed.com")
	if rig.probed["a.routed.com"] != 2 {
		t.Errorf("aged verdict not re-probed: %v", rig.probed)
	}
	// A name gaining a rule later is picked up on the next round.
	rig.rule("norule.org", rules.ActionAllow, "")
	rig.visit()
	if rig.probed["norule.org"] != 1 {
		t.Errorf("name not probed after its rule was added: %v", rig.probed)
	}
	if got := rig.splits(); len(got) != 0 {
		t.Errorf("splits without any challenge: %+v", got)
	}
}

func TestChallengeWatchNilSafe(t *testing.T) {
	var w *challengeWatch
	w.saw("x.com")
	if w.count(context.Background()) != 0 || len(w.list(context.Background()).Splits) != 0 {
		t.Error("nil watch reported something")
	}
}

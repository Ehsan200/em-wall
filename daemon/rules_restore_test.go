package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ehsan/em-wall/core/ipc"
	"github.com/ehsan/em-wall/core/rules"
)

func TestRestoreRules(t *testing.T) {
	ctx := context.Background()
	d, _, _ := subExitRig(t)
	if _, err := d.store.Add(ctx, rules.Rule{Pattern: "back.com", Action: rules.ActionBlock, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	res, err := d.restoreRules(ctx, ipc.RulesBulkRestoreParams{Rules: []ipc.RuleRestoreItem{
		{Pattern: "a.com", Action: "block", Enabled: true},
		{Pattern: "off.com", Action: "block", Enabled: false},
		{Pattern: "sub.com", Action: "route", Interface: "xraysub:Pool", Enabled: true},
		{Pattern: "back.com", Action: "block", Enabled: true},                          // re-added meanwhile
		{Pattern: "gone.com", Action: "route", Interface: "proxy:nope", Enabled: true}, // proxy deleted since
		{Pattern: "a.com", Action: "block", Enabled: true},                             // twice in one batch
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Restored) != 3 {
		t.Fatalf("restored %d, want 3: %+v", len(res.Restored), res)
	}
	if res.Restored[1].Enabled {
		t.Error("a disabled rule came back enabled")
	}
	if res.Restored[2].Interface != "xraysub:pool" {
		t.Errorf("interface not canonicalized: %q", res.Restored[2].Interface)
	}
	skip := map[string]string{}
	for _, s := range res.Skipped {
		skip[s.Pattern] = s.Reason
	}
	if skip["back.com"] != "exists" || skip["a.com"] != "exists" || skip["gone.com"] == "" || len(skip) != 3 {
		t.Errorf("skipped = %+v", res.Skipped)
	}
	if _, err := d.restoreRules(ctx, ipc.RulesBulkRestoreParams{}); err == nil {
		t.Error("empty restore accepted")
	}
}

func TestRestoreRulesExitAck(t *testing.T) {
	ctx := context.Background()
	d, sub, fps := subExitRig(t)
	now := time.Now().UTC()
	for i, fp := range fps {
		ip := "1.1.1.1"
		if i > 0 {
			ip = "2.2.2.2"
		}
		if err := d.xrayStore.RecordSubExit(ctx, sub.ID, fp, ip, "", now); err != nil {
			t.Fatal(err)
		}
	}
	batch := []ipc.RuleRestoreItem{
		{Pattern: "plain.com", Action: "block", Enabled: true},
		{Pattern: "multi.com", Action: "route", Interface: "xraysub:pool", Enabled: true},
	}
	// Exits not accepted: the whole batch is refused, nothing written.
	_, err := d.restoreRules(ctx, ipc.RulesBulkRestoreParams{Rules: batch})
	if err == nil || !strings.HasPrefix(err.Error(), "multi-exit:") {
		t.Fatalf("want multi-exit refusal, got %v", err)
	}
	if list, _ := d.store.List(ctx); len(list) != 0 {
		t.Fatalf("refused restore wrote %d rules", len(list))
	}
	// Confirmed: restored, and the exits are now accepted.
	res, err := d.restoreRules(ctx, ipc.RulesBulkRestoreParams{Rules: batch, AckSubs: []string{"Pool"}})
	if err != nil || len(res.Restored) != 2 {
		t.Fatalf("acked restore: %+v %v", res, err)
	}
	// Exits unchanged since acceptance: Undo restores without asking.
	res, err = d.restoreRules(ctx, ipc.RulesBulkRestoreParams{Rules: []ipc.RuleRestoreItem{
		{Pattern: "again.com", Action: "route", Interface: "xraysub:pool", Enabled: true},
	}})
	if err != nil || len(res.Restored) != 1 {
		t.Fatalf("restore within accepted exits: %+v %v", res, err)
	}
}

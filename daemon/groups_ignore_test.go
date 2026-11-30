package main

import (
	"context"
	"reflect"
	"testing"

	"github.com/ehsan/em-wall/core/ipc"
	"github.com/ehsan/em-wall/core/rules"
)

func TestSyncIgnoreSkipsAndRestores(t *testing.T) {
	ctx := context.Background()
	d := newTestDeps(t)
	g, err := d.store.AddCustomGroup(ctx, rules.CustomGroup{
		DisplayName: "Work", Patterns: []string{"*.a.com", "*.b.com", "*.c.com", "*.d.com"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.store.Add(ctx, rules.Rule{Pattern: "*.a.com", Action: rules.ActionBlock, Enabled: true}); err != nil {
		t.Fatal(err)
	}

	if err := d.setSyncIgnored(ctx, g.Key, []string{"*.B.com "}, false); err != nil {
		t.Fatal(err)
	}
	ig := loadSyncIgnores(ctx, d.store)
	if got := ig.list(g.Key); !reflect.DeepEqual(got, []string{"*.b.com"}) {
		t.Fatalf("ignored = %v", got)
	}
	if got := ig.filter(g.Key, []string{"*.b.com", "*.c.com"}); !reflect.DeepEqual(got, []string{"*.c.com"}) {
		t.Fatalf("filter = %v", got)
	}

	// A subset sync takes only what it names.
	res, err := d.syncGroup(ctx, ipc.GroupsSyncParams{Key: g.Key, Patterns: []string{"*.c.com"}})
	if err != nil || len(res.Created) != 1 || res.Created[0].Pattern != "*.c.com" {
		t.Fatalf("subset sync = %+v, %v", res, err)
	}
	// A full sync skips the ignored one.
	res, err = d.syncGroup(ctx, ipc.GroupsSyncParams{Key: g.Key})
	if err != nil || len(res.Created) != 1 || res.Created[0].Pattern != "*.d.com" {
		t.Fatalf("full sync = %+v, %v", res, err)
	}

	// Restored → offered and synced again.
	if err := d.setSyncIgnored(ctx, g.Key, []string{"*.b.com"}, true); err != nil {
		t.Fatal(err)
	}
	if got := loadSyncIgnores(ctx, d.store).list(g.Key); got != nil {
		t.Fatalf("after restore = %v", got)
	}
	res, err = d.syncGroup(ctx, ipc.GroupsSyncParams{Key: g.Key})
	if err != nil || len(res.Created) != 1 || res.Created[0].Pattern != "*.b.com" {
		t.Fatalf("sync after restore = %+v, %v", res, err)
	}
}

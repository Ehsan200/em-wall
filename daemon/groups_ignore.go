package main

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"sync"
)

// Sync ignores: a group's new domains are offered for sync (curated drift,
// MissingPatterns) or for adding to its definition (geosite drift, TagNew),
// but not every new domain is wanted — a user who routes "Google" through a
// proxy may not want a newly listed ad host there too. An ignored pattern
// stops being reported and is skipped by groups.sync / groups.sync-tag, so
// "Sync all" no longer brings it back. Kept per group in one settings row;
// groups.sync-ignore with Restore puts a pattern back on offer.
const settingGroupSyncIgnored = "group_sync_ignored"

// syncIgnoreMu serialises the read-modify-write of the settings row.
var syncIgnoreMu sync.Mutex

// syncIgnores maps group key → ignored patterns.
type syncIgnores map[string]map[string]bool

func loadSyncIgnores(ctx context.Context, store settingsReader) syncIgnores {
	out := syncIgnores{}
	v, _ := store.GetSetting(ctx, settingGroupSyncIgnored, "")
	if v == "" {
		return out
	}
	var raw map[string][]string
	if json.Unmarshal([]byte(v), &raw) != nil {
		return out
	}
	for k, pats := range raw {
		for _, p := range pats {
			if p = normIgnorePattern(p); p != "" {
				if out[k] == nil {
					out[k] = map[string]bool{}
				}
				out[k][p] = true
			}
		}
	}
	return out
}

func normIgnorePattern(p string) string { return strings.ToLower(strings.TrimSpace(p)) }

// filter drops key's ignored patterns from pats, keeping order. Returns nil
// for an empty result so DTO fields stay omitted.
func (ig syncIgnores) filter(key string, pats []string) []string {
	set := ig[key]
	if len(set) == 0 {
		return pats
	}
	var out []string
	for _, p := range pats {
		if !set[normIgnorePattern(p)] {
			out = append(out, p)
		}
	}
	return out
}

// list returns key's ignored patterns, sorted.
func (ig syncIgnores) list(key string) []string {
	set := ig[key]
	if len(set) == 0 {
		return nil
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// setSyncIgnored adds patterns to key's ignore list, or removes them when
// restore is set. Removing a group's last pattern drops its entry.
func (d *handlerDeps) setSyncIgnored(ctx context.Context, key string, patterns []string, restore bool) error {
	syncIgnoreMu.Lock()
	defer syncIgnoreMu.Unlock()
	ig := loadSyncIgnores(ctx, d.store)
	for _, p := range patterns {
		p = normIgnorePattern(p)
		if p == "" {
			continue
		}
		if restore {
			delete(ig[key], p)
			continue
		}
		if ig[key] == nil {
			ig[key] = map[string]bool{}
		}
		ig[key][p] = true
	}
	raw := map[string][]string{}
	for k := range ig {
		if l := ig.list(k); len(l) > 0 {
			raw[k] = l
		}
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return d.store.SetSetting(ctx, settingGroupSyncIgnored, string(b))
}

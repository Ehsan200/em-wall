package groups

import (
	"path/filepath"
	"strings"
)

// IconKeyForCustom picks the curated group whose shipped icon a user-created
// group should wear, or "" when none fits (the caller then draws the initials
// badge). Most custom groups are a curated service under another name — a
// geosite suggestion ("geosite:telegram"), a hand-made "My GitHub", or a
// trimmed copy of a curated list — and an initials square beside the real
// logos reads as a stale icon.
//
// Tried in order, first hit wins:
//  1. the geosite tag it was created from names a curated group;
//  2. its display name names one (key or display name, case-insensitive);
//  3. at least half of its domain patterns belong to one curated group
//     (the group owning the most of them).
func IconKeyForCustom(displayName, sourceTag string, patterns []string) string {
	if k := strings.ToLower(strings.TrimSpace(sourceTag)); k != "" && hasIconFile(k) {
		return k
	}
	name := strings.ToLower(strings.TrimSpace(displayName))
	slug := strings.Join(strings.FieldsFunc(name, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	}), "-")
	known := KnownGroups()
	for _, g := range known {
		if !hasIconFile(g.Key) {
			continue
		}
		if g.Key == slug || strings.ToLower(g.DisplayName) == name {
			return g.Key
		}
	}
	votes := map[string]int{}
	total := 0
	for _, p := range patterns {
		host := strings.TrimPrefix(strings.TrimSpace(p), "*.")
		if host == "" {
			continue
		}
		total++
		if k, _, ok := GroupForKey(host); ok {
			votes[k]++
		}
	}
	best, bestN := "", 0
	for _, g := range known { // registry order breaks ties
		if n := votes[g.Key]; n > bestN && hasIconFile(g.Key) {
			best, bestN = g.Key, n
		}
	}
	if bestN > 0 && bestN*2 >= total {
		return best
	}
	return ""
}

// hasIconFile reports whether key has a real brand icon bundled (not just
// the drawn badge every curated group has).
func hasIconFile(key string) bool {
	for _, ext := range []string{".svg", ".png", ".ico"} {
		if _, err := iconFS.Open(filepath.Join("icons", key+ext)); err == nil {
			return true
		}
	}
	return false
}

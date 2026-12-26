package rules

import (
	"net/netip"
	"sort"
)

// Via says where a planned kernel route sends its packets.
type Via int

const (
	// ViaRule sends them out the rule's own interface.
	ViaRule Via = iota
	// ViaDirect sends them out the machine's own connection (the default
	// gateway), past a wider route that would carry them elsewhere.
	ViaDirect
	// ViaDrop sends them to the proxy utun, where the netstack finds the
	// block rule and drops them.
	ViaDrop
)

// PlannedRoute is one kernel route. Dest is a bare address (a host route)
// or "addr/bits" (a network route), in the form routing.Manager accepts.
type PlannedRoute struct {
	Dest   string
	RuleID int64 // 0 for a direct range that belongs to no rule
	Via    Via
}

// RoutePlan returns the kernel routes that make the kernel's longest-prefix
// match agree with MostSpecificIP.
//
// The kernel only knows the routes we install, so a rule that wins inside a
// routed range needs a route of its own there: without one its packets
// follow the wider route, whatever the rule says. Every enabled route rule
// therefore gets a route, and an allow or block rule gets one when a wider
// route rule covers it. Outside any routed range an allow already matches
// the default route, and needs nothing.
//
// direct lists ranges that must leave on the machine's own connection
// whatever the route rules say (call media, daemon/calls.go). They override
// route rules for exactly those ranges, including a route rule narrower
// than one of them. A block rule still wins over them.
//
// Exactly one route is planned per destination, in a stable order.
func RoutePlan(rs []Rule, direct []netip.Prefix) []PlannedRoute {
	// One rule per prefix: the same prefix twice is decided by the lower ID.
	winner := map[netip.Prefix]Rule{}
	for _, r := range rs {
		if !r.Enabled {
			continue
		}
		p, ok := rulePrefix(r.Pattern)
		if !ok {
			continue
		}
		if cur, dup := winner[p]; !dup || r.ID < cur.ID {
			winner[p] = r
		}
	}
	// routedAround: a route rule wider than p covers it.
	routedAround := func(p netip.Prefix) bool {
		for q, r := range winner {
			if r.Action == ActionRoute && q.Bits() < p.Bits() && q.Contains(p.Addr()) {
				return true
			}
		}
		return false
	}
	insideDirect := func(p netip.Prefix) bool {
		for _, d := range direct {
			if d.Bits() <= p.Bits() && d.Contains(p.Addr()) {
				return true
			}
		}
		return false
	}

	out := make([]PlannedRoute, 0, len(winner)+len(direct))
	for p, r := range winner {
		pr := PlannedRoute{Dest: prefixDest(p), RuleID: r.ID}
		switch r.Action {
		case ActionRoute:
			if insideDirect(p) {
				pr.Via = ViaDirect
			}
		case ActionAllow:
			if !routedAround(p) {
				continue
			}
			pr.Via = ViaDirect
		case ActionBlock:
			if !routedAround(p) {
				continue
			}
			pr.Via = ViaDrop
		default:
			continue
		}
		out = append(out, pr)
	}
	for _, d := range direct {
		d = d.Masked()
		if _, own := winner[d]; own || !routedAround(d) {
			continue
		}
		out = append(out, PlannedRoute{Dest: prefixDest(d), Via: ViaDirect})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dest < out[j].Dest })
	return out
}

// rulePrefix is ParseCIDR as a netip.Prefix, with v4 kept as v4.
func rulePrefix(pattern string) (netip.Prefix, bool) {
	n, ok := ParseCIDR(pattern)
	if !ok {
		return netip.Prefix{}, false
	}
	ip := n.IP
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return netip.Prefix{}, false
	}
	ones, _ := n.Mask.Size()
	return netip.PrefixFrom(addr, ones).Masked(), true
}

// prefixDest renders a prefix for routing.Manager: a single address as a
// host route, anything wider as a network.
func prefixDest(p netip.Prefix) string {
	if p.IsSingleIP() {
		return p.Addr().String()
	}
	return p.String()
}

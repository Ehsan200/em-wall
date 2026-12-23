package rules

import (
	"net/netip"
	"sort"
)

// StaticRoute is one kernel route an IP/CIDR route rule needs. Dest is a
// bare address (a host route) or "addr/bits" (a network route), in the
// form routing.Manager.InstallStatic accepts.
type StaticRoute struct {
	Dest   string
	RuleID int64
}

// RoutePlan returns the kernel routes each enabled IP/CIDR route rule
// needs, keyed by rule ID.
//
// A route rule's network normally becomes one route. An enabled allow rule
// nested inside it is a direct exception: MostSpecificIP lets the allow
// win for the addresses it covers, so the route must not carry them
// either. Otherwise the kernel still sends those packets into the rule's
// interface, the netstack finds the allow and has no proxy to give them,
// and the traffic is dropped rather than sent direct. So the route is
// installed as its network minus every allow rule that wins over it: the
// smallest set of prefixes covering what is left. The hole then follows
// the default route, whatever that is at the moment, so a network change
// needs nothing re-installed.
//
// "Wins" is exactly MostSpecificIP's order: a longer prefix, or the same
// prefix with a lower ID. Once a route is carved, the route rules nested in
// it are cut out too: each carries its own region, minus its own
// exceptions. Without that the outer route's pieces can land on exactly a
// nested route's prefix (both carve around the same allow), and the kernel
// holds one route per destination, so one rule would silently take the
// other's traffic. A route with no allow inside it is installed whole, as
// before, and the kernel's longest match handles routes nested in it. Block
// rules are left alone: their packets reach the netstack, which drops them.
func RoutePlan(rs []Rule) map[int64][]StaticRoute {
	type ipRule struct {
		r Rule
		p netip.Prefix
	}
	var routes, nested []ipRule // nested: every rule that can win inside a route
	for _, r := range rs {
		if !r.Enabled {
			continue
		}
		p, ok := rulePrefix(r.Pattern)
		if !ok {
			continue
		}
		switch r.Action {
		case ActionRoute:
			routes = append(routes, ipRule{r, p})
			nested = append(nested, ipRule{r, p})
		case ActionAllow:
			nested = append(nested, ipRule{r, p})
		}
	}

	out := make(map[int64][]StaticRoute, len(routes))
	for _, rt := range routes {
		var holes []netip.Prefix
		hasAllow := false
		for _, n := range nested {
			if n.r.ID == rt.r.ID || n.p.Addr().Is4() != rt.p.Addr().Is4() || !rt.p.Contains(n.p.Addr()) {
				continue
			}
			if n.p.Bits() > rt.p.Bits() || (n.p.Bits() == rt.p.Bits() && n.r.ID < rt.r.ID) {
				holes = append(holes, n.p)
				hasAllow = hasAllow || n.r.Action == ActionAllow
			}
		}
		if !hasAllow {
			// Unchanged from before carve-outs existed: the pattern as
			// written, so a bare-address rule stays a host route.
			out[rt.r.ID] = []StaticRoute{{Dest: rt.r.Pattern, RuleID: rt.r.ID}}
			continue
		}
		pieces := SubtractPrefixes(rt.p, holes)
		routesFor := make([]StaticRoute, 0, len(pieces))
		for _, piece := range pieces {
			routesFor = append(routesFor, StaticRoute{Dest: prefixDest(piece), RuleID: rt.r.ID})
		}
		out[rt.r.ID] = routesFor
	}
	return out
}

// SubtractPrefixes returns the smallest set of prefixes that covers base
// minus every hole, in address order. Holes of the other address family,
// or outside base, are ignored; a hole covering base leaves nothing.
func SubtractPrefixes(base netip.Prefix, holes []netip.Prefix) []netip.Prefix {
	base = base.Masked()
	var relevant []netip.Prefix
	for _, h := range holes {
		h = h.Masked()
		if h.Addr().Is4() == base.Addr().Is4() && h.Overlaps(base) {
			relevant = append(relevant, h)
		}
	}
	var out []netip.Prefix
	subtract(base, relevant, &out)
	sort.Slice(out, func(i, j int) bool { return out[i].Addr().Less(out[j].Addr()) })
	return out
}

// subtract splits p in halves until each piece either touches no hole (kept)
// or sits inside one (dropped). Depth is bounded by the address length, and
// only the pieces on a path to a hole are split, so the cost is about
// holes × bits.
func subtract(p netip.Prefix, holes []netip.Prefix, out *[]netip.Prefix) {
	var touching []netip.Prefix
	for _, h := range holes {
		if !h.Overlaps(p) {
			continue
		}
		if h.Bits() <= p.Bits() {
			return // h contains p
		}
		touching = append(touching, h)
	}
	if len(touching) == 0 {
		*out = append(*out, p)
		return
	}
	lo, hi := halves(p)
	subtract(lo, touching, out)
	subtract(hi, touching, out)
}

// halves splits p into its two prefixes one bit longer.
func halves(p netip.Prefix) (netip.Prefix, netip.Prefix) {
	bits := p.Bits() + 1
	lo := netip.PrefixFrom(p.Addr(), bits).Masked()
	b := lo.Addr().AsSlice()
	i := (bits - 1) / 8
	b[i] |= 0x80 >> uint((bits-1)%8)
	hiAddr, _ := netip.AddrFromSlice(b)
	return lo, netip.PrefixFrom(hiAddr, bits)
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

// prefixDest renders a carved piece for routing.Manager: a single address
// as a host route, anything wider as a network.
func prefixDest(p netip.Prefix) string {
	if p.IsSingleIP() {
		return p.Addr().String()
	}
	return p.String()
}

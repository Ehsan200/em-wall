package main

import (
	"context"
	"log"
	"net/netip"
	"sort"
	"strings"

	"github.com/ehsan/em-wall/core/proxy"
	"github.com/ehsan/em-wall/core/routing"
	"github.com/ehsan/em-wall/core/rules"
	"github.com/ehsan/em-wall/core/xray"
)

// Kernel routes for IP/CIDR rules, and for ranges that must leave direct.
//
// A route rule's range is pinned to its interface (the daemon's utun for
// proxy-style targets). A range inside it that must leave on the machine's
// own connection — an allow rule, or call media while a call switch has it
// direct (calls.go) — gets a narrower route through the default gateway, and
// the kernel's longest match does the rest (rules.RoutePlan). If such a
// route can't be installed, that traffic simply stays on the wider route.
//
// Gateway routes name the current network's router, so they are re-pointed
// on every network change, and they outlive a crash (a utun route vanishes
// with its interface, these don't). directRoutesSetting therefore records
// them, and the next start removes what is left.

const directRoutesSetting = "direct_routes"

// uplink is the machine's own way out for one address family.
type uplink struct {
	iface   string
	gateway string // "" when the default route is a tunnel with no next hop
}

// readUplink reads the primary route of one family.
func readUplink(v6 bool) (uplink, bool) {
	family := "IPv4"
	if v6 {
		family = "IPv6"
	}
	return uplinkFrom(primaryRouteOf(family))
}

// uplinkFrom parses primaryRouteOf's "iface|router|service".
func uplinkFrom(fingerprint string) (uplink, bool) {
	f := strings.Split(fingerprint, "|")
	if len(f) < 2 || f[0] == "" {
		return uplink{}, false
	}
	u := uplink{iface: f[0], gateway: f[1]}
	if a, err := netip.ParseAddr(u.gateway); err == nil && a.Is6() && a.IsLinkLocalUnicast() && a.Zone() == "" {
		u.gateway += "%" + u.iface // a link-local router needs its interface
	}
	return u, true
}

func (d *handlerDeps) uplink(v6 bool) (uplink, bool) {
	if d.uplinkFn != nil {
		return d.uplinkFn(v6)
	}
	return readUplink(v6)
}

// reconcileIPRoutes makes the kernel's static routes match the enabled
// IP/CIDR rules and the ranges the call switches send direct. It is a full
// sync: routes nothing wants any more are removed, so it is safe to call
// after every rule change. Best-effort: a route that fails is logged, not
// fatal. Returns the destinations that should have a direct route but don't.
func (d *handlerDeps) reconcileIPRoutes(ctx context.Context) (missing []string) {
	if d.router == nil || d.store == nil {
		return nil
	}
	d.routeMu.Lock()
	defer d.routeMu.Unlock()
	if d.routesOff() {
		return nil
	}
	rs, err := d.store.List(ctx)
	if err != nil {
		log.Printf("em-walld: reconcile IP routes: list rules: %v", err)
		return nil
	}
	// Rules bound to an outbound set carry an indirect interface; resolve
	// it here the same way decision.Engine does for the DNS path,
	// otherwise a set-bound IP/CIDR rule would try to route via the
	// literal string "xrayset:NAME".
	rs = d.expandRuleIfaces(ctx, rs)
	ifaces := make(map[int64]string, len(rs))
	for _, r := range rs {
		ifaces[r.ID] = r.Interface
	}

	type way struct {
		up uplink
		ok bool
	}
	ways := map[bool]way{} // by family; read only when a direct route needs it
	var want []routing.StaticRoute
	var direct []string
	for _, p := range rules.RoutePlan(rs, d.calls.directRanges()) {
		sr := routing.StaticRoute{Dest: p.Dest, RuleID: p.RuleID}
		switch p.Via {
		case rules.ViaRule:
			sr.Iface = ifaces[p.RuleID]
			if proxy.IsProxyInterface(sr.Iface) || xray.IsXrayInterface(sr.Iface) {
				sr.Iface = d.proxyTun // "" = proxy routing disabled (utun didn't open)
			}
		case rules.ViaDrop:
			sr.Iface = d.proxyTun
		case rules.ViaDirect:
			direct = append(direct, p.Dest)
			v6 := strings.Contains(p.Dest, ":")
			w, read := ways[v6]
			if !read {
				w.up, w.ok = d.uplink(v6)
				ways[v6] = w
			}
			sr.Iface, sr.Gateway = w.up.iface, w.up.gateway
		}
		if sr.Iface == "" {
			continue
		}
		want = append(want, sr)
	}

	// Recorded before they are installed, so a crash in between is covered.
	d.saveDirectRoutes(ctx, direct)
	if err := d.router.SyncStatic(ctx, want); err != nil {
		log.Printf("em-walld: reconcile IP routes: %v", err)
	}
	if len(direct) > 0 {
		have := map[string]string{}
		for _, a := range d.router.Active() {
			have[a.Host] = a.Interface
		}
		for _, dest := range direct {
			w := ways[strings.Contains(dest, ":")]
			if !w.ok || have[dest] != w.up.iface {
				missing = append(missing, dest)
			}
		}
	}
	d.calls.rulesChanged()
	return missing
}

// saveDirectRoutes records the destinations routed through the machine's own
// gateway. Called with routeMu held.
func (d *handlerDeps) saveDirectRoutes(ctx context.Context, dests []string) {
	sort.Strings(dests)
	v := strings.Join(dests, ",")
	if d.directSaved != nil && *d.directSaved == v {
		return
	}
	if err := d.store.SetSetting(ctx, directRoutesSetting, v); err != nil {
		log.Printf("em-walld: record direct routes: %v", err)
		return
	}
	d.directSaved = &v
}

// dropLeftoverRoutes removes the direct routes a previous run was killed
// with. Call once at start, before the first reconcile.
func (d *handlerDeps) dropLeftoverRoutes(ctx context.Context) {
	d.routeMu.Lock()
	defer d.routeMu.Unlock()
	v, _ := d.store.GetSetting(ctx, directRoutesSetting, "")
	for _, dest := range splitCSV(v) {
		if err := d.router.DeleteLeftover(ctx, dest); err != nil {
			log.Printf("em-walld: remove leftover direct route: %v", err)
		}
	}
	d.saveDirectRoutes(ctx, nil)
}

// flushRoutes removes every route em-wall installed: on shutdown, and when
// the power switch leaves On. Waits for a sync in progress, whose routes
// would otherwise land after the flush.
func (d *handlerDeps) flushRoutes(ctx context.Context) {
	if d.router == nil {
		return
	}
	d.routeMu.Lock()
	defer d.routeMu.Unlock()
	d.router.Flush(ctx)
	if d.store != nil {
		d.saveDirectRoutes(ctx, nil)
	}
}

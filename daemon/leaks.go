package main

import (
	"context"
	"log"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ehsan/em-wall/core/decision"
	"github.com/ehsan/em-wall/core/geo"
	"github.com/ehsan/em-wall/core/groups"
	"github.com/ehsan/em-wall/core/ipc"
	"github.com/ehsan/em-wall/core/rules"
)

// The leak detector finds connections that go out directly although a
// route rule means them to go through a proxy (or a utun).
//
// em-wall catches traffic at DNS time. An app that never asks the system
// resolver slips past: Telegram dials its data centres by IP, browsers can
// run their own DNS-over-HTTPS, and an app keeps using an address it
// cached before a rule existed. The system connection table (nettop, as
// for the direct map) shows every socket with the interface it leaves by,
// so a socket to an address a routed service owns, leaving by anything but
// the rule's interface, is a leak. "Owns" is:
//
//   - an IP/CIDR route rule's range — the route is missing (kind
//     route-missing);
//   - the geoip.dat ranges of a group whose names the user routes, e.g.
//     geoip:telegram for a routed Telegram group (kind no-ip-rule). The fix
//     offered is an IP rule for that range, bound like the group's rules.
//
// Only while the power switch is on: in blocks-only and off nothing is
// supposed to be routed. Observation only — the detector changes nothing.

const (
	leakScanInterval = 30 * time.Second
	leakScanFresh    = 10 * time.Second // leaks.list rescans past this age
	leakForget       = 10 * time.Minute // a leak unseen this long is dropped
	leakTargetsTTL   = 5 * time.Minute  // rebuild the watched ranges
	leakCap          = 100
	// Ranges wider than this aren't one service's (a geoip tag can carry a
	// broad block); matching them would flag unrelated traffic.
	leakMinBits4 = 8
	leakMinBits6 = 16
)

// leakTarget is one watched range and the rule it belongs to.
type leakTarget struct {
	prefix    netip.Prefix
	kind      string // ipc.LeakRouteMissing | ipc.LeakNoIPRule
	groupKey  string
	groupName string
	ruleID    int64
	pattern   string // the rule's pattern
	iface     string // the rule's stored interface (as the user wrote it)
	expect    string // the interface a routed socket leaves by
}

type leakFinding struct {
	ipc.LeakDTO
	first, last time.Time
}

type leakWatch struct {
	d       *handlerDeps
	sampler *directSampler
	now     func() time.Time
	// targetsFn builds the watched ranges; tests replace it.
	targetsFn func(ctx context.Context) []leakTarget

	mu        sync.Mutex
	targets   []leakTarget
	targetsAt time.Time
	scannedAt time.Time
	found     map[string]*leakFinding // app|ip
}

func newLeakWatch(d *handlerDeps) *leakWatch {
	w := &leakWatch{d: d, sampler: newDirectSampler(), now: time.Now, found: map[string]*leakFinding{}}
	w.targetsFn = w.buildTargets
	return w
}

func (w *leakWatch) run(ctx context.Context) {
	if w == nil {
		return
	}
	t := time.NewTicker(leakScanInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.mu.Lock()
			w.scanLocked(ctx)
			w.mu.Unlock()
		}
	}
}

// list returns current findings, rescanning when the last scan is stale.
func (w *leakWatch) list(ctx context.Context) ipc.LeaksResult {
	if w == nil {
		return ipc.LeaksResult{}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.now().Sub(w.scannedAt) >= leakScanFresh {
		w.scanLocked(ctx)
	}
	res := ipc.LeaksResult{Active: !w.d.routesOff(), Leaks: []ipc.LeakDTO{}}
	if !w.scannedAt.IsZero() {
		res.ScannedAt = w.scannedAt.UTC().Format(time.RFC3339)
	}
	for _, f := range w.found {
		dto := f.LeakDTO
		dto.FirstSeen = f.first.UTC().Format(time.RFC3339)
		dto.LastSeen = f.last.UTC().Format(time.RFC3339)
		res.Leaks = append(res.Leaks, dto)
	}
	sort.Slice(res.Leaks, func(i, j int) bool {
		a, b := res.Leaks[i], res.Leaks[j]
		if a.LastSeen != b.LastSeen {
			return a.LastSeen > b.LastSeen
		}
		if a.App != b.App {
			return a.App < b.App
		}
		return a.IP < b.IP
	})
	return res
}

// count is the number of current findings, for the status line.
func (w *leakWatch) count() int {
	if w == nil {
		return 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.found)
}

// leaking reports whether a socket is one of the current findings.
func (w *leakWatch) leaking(c directFlow) bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.found[c.app+"|"+c.remote.String()] != nil
}

func (w *leakWatch) scanLocked(ctx context.Context) {
	now := w.now()
	w.scannedAt = now
	if w.d.routesOff() {
		w.found = map[string]*leakFinding{}
		return
	}
	if w.targets == nil || now.Sub(w.targetsAt) >= leakTargetsTTL {
		w.targets, w.targetsAt = w.targetsFn(ctx), now
	}
	if len(w.targets) == 0 {
		w.found = map[string]*leakFinding{}
		return
	}
	var loc geo.Locator = noLocator{}
	if w.d.geoDB != nil {
		loc = w.d.geoDB
	}
	seen := map[string]bool{}
	for _, c := range w.sampler.sample(ctx, now) {
		if w.d.meantDirect(c.remote) {
			continue
		}
		t, ok := matchLeak(w.targets, c)
		if !ok {
			continue
		}
		key := c.app + "|" + c.remote.String()
		f := w.found[key]
		if f == nil {
			if len(w.found) >= leakCap {
				continue
			}
			f = &leakFinding{first: now, LeakDTO: ipc.LeakDTO{
				App: c.app, IP: c.remote.String(), Iface: c.iface, Kind: t.kind,
				GroupKey: t.groupKey, GroupName: t.groupName,
				RuleID: t.ruleID, RulePattern: t.pattern, RuleIface: t.iface,
				Suggest: t.prefix.String(),
			}}
			if l, ok := loc.Locate(c.remote); ok {
				f.Org, f.Country = l.Org, l.Country
				f.CountryName, f.City = l.CountryName, l.City
				f.Lat, f.Lon, f.Precision = l.Lat, l.Lon, l.Precision
			}
			w.found[key] = f
			w.d.mapHist.event(ipc.MapEventLeak, c.app)
			log.Printf("em-walld: leak: %s → %s via %s bypasses rule %q (%s)", c.app, c.remote, c.iface, t.pattern, t.kind)
		}
		if !seen[key] {
			seen[key] = true
			f.Conns, f.RateUp, f.RateDown = 0, 0, 0
		}
		f.Conns++
		f.RateUp += c.rateOut
		f.RateDown += c.rateIn
		f.Iface = c.iface
		f.last = now
	}
	for k, f := range w.found {
		a, _ := netip.ParseAddr(f.IP)
		if now.Sub(f.last) >= leakForget || w.d.meantDirect(a) {
			delete(w.found, k)
		} else if !seen[k] {
			f.Conns, f.RateUp, f.RateDown = 0, 0, 0 // remembered, not open right now
		}
	}
}

// meantDirect reports whether a leaves direct on purpose although a route
// rule covers it: call media while its switch sends it direct, or an allow
// rule that wins over the route.
func (d *handlerDeps) meantDirect(a netip.Addr) bool {
	for _, p := range d.calls.directRanges() {
		if p.Contains(a) {
			return true
		}
	}
	if d.engine == nil || !a.IsValid() {
		return false
	}
	dec := d.engine.DecideIP(net.IP(a.AsSlice()))
	return dec.Outcome == decision.OutcomeAllow && dec.RuleID != 0
}

// matchLeak reports the first target whose range holds c's address when c
// doesn't leave by that target's interface.
func matchLeak(targets []leakTarget, c directFlow) (leakTarget, bool) {
	for _, t := range targets {
		if !t.prefix.Contains(c.remote) {
			continue
		}
		if t.expect != "" && c.iface == t.expect {
			return leakTarget{}, false // routed as the rule says
		}
		return t, true
	}
	return leakTarget{}, false
}

// buildTargets turns the enabled route rules into watched ranges: IP
// rules' own ranges first, then the geoip ranges of each routed group.
func (w *leakWatch) buildTargets(ctx context.Context) []leakTarget {
	d := w.d
	if d.store == nil {
		return nil
	}
	rs, err := d.store.List(ctx)
	if err != nil {
		return nil
	}
	expect := func(iface string) string {
		if strings.HasPrefix(iface, "utun") {
			return iface
		}
		return d.proxyTun // proxy:/xray:/xrayset:/xraysub: all ride the daemon's utun
	}

	var out []leakTarget
	var nonIP []rules.Rule
	for _, r := range rs {
		if !r.Enabled || r.Action != rules.ActionRoute || r.Interface == "" {
			continue
		}
		if !rules.IsIPRule(r.Pattern) {
			nonIP = append(nonIP, r)
			continue
		}
		n, _ := rules.ParseCIDR(r.Pattern)
		if p, ok := prefixFromNet(n.String()); ok {
			out = append(out, leakTarget{prefix: p, kind: ipc.LeakRouteMissing,
				ruleID: r.ID, pattern: r.Pattern, iface: r.Interface, expect: expect(r.Interface)})
		}
	}
	if len(nonIP) == 0 || d.geoDB == nil {
		return out
	}

	// Routed groups: the first route rule (lowest ID) of each group stands
	// for it — its interface is what a suggested IP rule gets.
	type groupDef struct {
		key, name string
		tags      []string
		patterns  []string
	}
	var defs []groupDef
	for _, g := range groups.KnownGroups() {
		defs = append(defs, groupDef{key: g.Key, name: g.DisplayName, tags: []string{g.Key},
			patterns: d.effectiveGroupPatterns(ctx, g)})
	}
	if custom, err := d.store.ListCustomGroups(ctx); err == nil {
		for _, g := range custom {
			var tags []string
			if g.SourceTag != "" {
				tags = []string{g.SourceTag}
			}
			defs = append(defs, groupDef{key: g.Key, name: g.DisplayName, tags: tags, patterns: g.Patterns})
		}
	}
	sort.Slice(nonIP, func(i, j int) bool { return nonIP[i].ID < nonIP[j].ID })
	done := map[string]bool{}
	for _, r := range nonIP {
		for _, g := range defs {
			if done[g.key] || len(g.tags) == 0 || !ruleBelongsToGroup(r.Pattern, g.patterns) {
				continue
			}
			done[g.key] = true
			for _, tag := range g.tags {
				if leakSharedNetworkTags[strings.ToUpper(tag)] {
					continue
				}
				t, ok := d.geoDB.Tag(tag)
				if !ok {
					continue
				}
				for _, c := range t.CIDRs {
					p, ok := prefixFromNet(c)
					if !ok {
						continue
					}
					out = append(out, leakTarget{prefix: p, kind: ipc.LeakNoIPRule,
						groupKey: g.key, groupName: g.name,
						ruleID: r.ID, pattern: r.Pattern, iface: r.Interface, expect: expect(r.Interface)})
				}
			}
			break
		}
	}
	if len(out) > 0 {
		log.Printf("em-walld: leak watch: %d ranges from route rules", len(out))
	}
	return out
}

// leakSharedNetworkTags are geoip tags whose ranges are a network many
// unrelated sites sit behind (CDNs, clouds), not one service's servers:
// geoip:cloudflare is ~900 ranges fronting a large share of the web. A
// routed Cloudflare group (its own products only) must not turn every
// direct socket to a Cloudflare-fronted site into a "leak".
var leakSharedNetworkTags = map[string]bool{
	"CLOUDFLARE": true, "FASTLY": true, "AKAMAI": true, "AMAZON": true, "AWS": true,
	"AZURE": true, "CLOUDFRONT": true, "GCP": true,
}

// prefixFromNet parses a CIDR, refusing ranges too broad to be one
// service's.
func prefixFromNet(s string) (netip.Prefix, bool) {
	p, err := netip.ParsePrefix(s)
	if err != nil {
		return netip.Prefix{}, false
	}
	p = p.Masked()
	min := leakMinBits4
	if p.Addr().Is6() {
		min = leakMinBits6
	}
	if p.Bits() < min {
		return netip.Prefix{}, false
	}
	return p, true
}

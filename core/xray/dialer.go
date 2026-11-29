package xray

import (
	"encoding/json"
	"fmt"
	"strings"
)

// A master entry's Dialer field is a comma-separated list of typed refs
// naming the outbounds its sockopt.dialerProxy chain draws from. All
// referenced nodes are merged into one per-master leastLoad balancer, so
// the master's own server connection is tunneled through whichever of
// them the burst observatory currently rates fastest+healthiest.
const (
	DialerKindXray    = "xray"    // a single user xray entry
	DialerKindXraysub = "xraysub" // all active nodes of a subscription
	DialerKindProxy   = "proxy"   // a user proxy upstream
)

// Burst-observatory probe defaults (user-overridable via GenerateOptions).
// The burst observatory health-pings each node every DefaultProbeInterval
// and keeps a rolling window of DefaultProbeSampling results. A node whose
// ping FAILS (dial error / timeout) is demoted by leastLoad on that single
// sample — no slow 60s average like the classic observatory — so a bad
// node is switched away from within ~one interval.
//
// Each ping is a full outbound dial through the node, so the CPU/heat cost
// scales with pool_size / interval. 5s is a trade for unstable uplinks: the
// balancer's view of a node spans sampling × interval, so at 10s a node that
// died kept winning connections for up to half a minute and one that came
// back waited as long to be picked again. The cost stays small because the
// pool is bounded by each subscription's EffectiveCap and dead nodes are
// parked out of it (daemon/xray_nodepark.go), leaving only live ones pinged.
//
// Window and timeout are sized for a lossy uplink: with 2 samples and a 3s
// timeout, one retransmitted handshake failed a node and a second flipped
// the balancer, so on a flaky link nodes churned constantly (and the
// failures filled the error log). 5s rides out a single slow ping; a node
// that is actually dead still fails every one.
//
// Six samples (a 30s window), not three: leastLoad ranks nodes by the
// standard deviation of their window, and the daemon's shortlist
// (daemon/xray_shortlist.go) reads the same window's average and failure
// count. Over three pings a deviation is mostly noise, and one lost ping
// is a 33% failure rate — enough to cross the balancer's tolerance.
const (
	DefaultProbeURL      = "http://www.gstatic.com/generate_204"
	DefaultProbeInterval = "5s" // per-node health-ping cadence
	DefaultProbeSampling = 6    // rolling window of samples per node
	DefaultProbeTimeout  = "5s" // a ping past this counts as a failure
	// ObservatorySelectorPrefix matches every slot member outbound so a
	// single top-level burst observatory feeds all per-master balancers.
	ObservatorySelectorPrefix = "slot"
)

// DialerRef is one parsed entry of a master's Dialer field.
type DialerRef struct {
	Kind string // DialerKind*
	Name string // normalized entry/subscription/proxy name
}

// ParseDialer parses a Dialer field ("xray:a,xraysub:b,proxy:c"). Empty
// input yields (nil, nil). Every item must carry a known kind prefix and
// a valid name.
func ParseDialer(s string) ([]DialerRef, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	var out []DialerRef
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		kind, name, ok := strings.Cut(p, ":")
		if !ok {
			return nil, fmt.Errorf("%w: %q missing kind prefix (want xray:/xraysub:/proxy:)", ErrInvalidDialer, p)
		}
		kind = strings.ToLower(strings.TrimSpace(kind))
		name = normalizeName(name)
		switch kind {
		case DialerKindXray, DialerKindXraysub, DialerKindProxy:
		default:
			return nil, fmt.Errorf("%w: unknown kind %q in %q", ErrInvalidDialer, kind, p)
		}
		if !ValidName(name) {
			return nil, fmt.Errorf("%w: invalid name in %q", ErrInvalidDialer, p)
		}
		out = append(out, DialerRef{Kind: kind, Name: name})
	}
	return out, nil
}

// FormatDialer renders refs back to the canonical stored form.
func FormatDialer(refs []DialerRef) string {
	parts := make([]string, len(refs))
	for i, r := range refs {
		parts[i] = r.Kind + ":" + r.Name
	}
	return strings.Join(parts, ",")
}

// RefsByKind groups ref names by kind for daemon-side existence checks.
func RefsByKind(refs []DialerRef) (xrayNames, subNames, proxyNames []string) {
	for _, r := range refs {
		switch r.Kind {
		case DialerKindXray:
			xrayNames = append(xrayNames, r.Name)
		case DialerKindXraysub:
			subNames = append(subNames, r.Name)
		case DialerKindProxy:
			proxyNames = append(proxyNames, r.Name)
		}
	}
	return
}

// DialerMember is one resolved outbound loaded into a master's slot. Key
// is a stable identity (node fingerprint, or "xray-NAME"/"proxy-NAME")
// used to build the member's tag so live add/remove (P4) can target it.
type DialerMember struct {
	Key      string
	Outbound json.RawMessage
}

// DialerSlot is a fully resolved per-master balancer slot: the master
// entry whose sockopt is wired to it, the slot index (→ port + tags),
// and the member outbounds the balancer selects among.
//
// Aliases are further masters whose Dialer resolves to the very same refs.
// They share this slot's inbound, balancer and members instead of getting a
// copy each: every copy is a full set of outbounds the burst observatory
// health-pings on its own, so six masters on one subscription used to mean
// six probes per node per interval — through the same link the user's
// traffic is trying to use.
//
// Preferred, when non-empty, is the daemon's shortlist of member keys, best
// first (daemon/xray_shortlist.go). The balancer spreads connections over
// these and falls back to the rest only when they fail — see Generate.
type DialerSlot struct {
	Master    string
	Aliases   []string
	Index     int
	Members   []DialerMember
	Preferred []string

	// PoolKey identifies the pool (the sorted dialer refs), stable across
	// master renames; the daemon keys per-pool strategy state by it.
	PoolKey string
	// Strategy is the pool's effective switch strategy: StrategyStable,
	// StrategyAgile or StrategyManual ("" = stable). Auto: chosen by the
	// daemon's classifier rather than set. Pinned are a manual pool's
	// pinned member keys (its Members are exactly these).
	Strategy string
	Auto     bool
	Pinned   []string
	// Expected overrides how many members the balancer spreads over (0 =
	// slotBalancerExpected); an agile pool spreads over every live member
	// it picked. Fallback, when a present member, overrides the fallback
	// (an agile pool's spare: answering, but carrying nothing).
	Expected int
	Fallback string

	// Broken are member keys the daemon's path prober caught failing on the
	// real path (daemon/xray_pathprobe.go): the node chokes a transfer past
	// a few KB, or can't carry one of the slot's masters. Their observatory
	// pings can look perfect — the ping is too small to notice — so
	// Generate costs them behind every other member and never names one as
	// the fallback. Still a ranking, not an exclusion.
	Broken []string

	// Proven are member keys the path prober has seen carry every master on
	// the slot — a URL test through each master chained over that one
	// member passed, and nothing has failed since. A ping only says a node
	// reaches the probe URL; it says nothing about whether the node reaches
	// the master's server (a pool on two subscriptions can hold a dozen fast
	// nodes that can't). When any are present, Generate costs every other
	// usable member behind them, caps the balancer's spread at their count
	// and takes the fallback from them, and the shortlist and agile pick
	// choose only among them. Empty (nothing tested yet, or nothing passed)
	// leaves the old ranking. Never set on an exit-only slot: it has no
	// master to test.
	Proven []string

	// Exits are subscriptions that rules use as an exit through this slot
	// (docs/xray-sub-exit.md): the hidden proxy row SubProxyName(SubID)
	// points at the slot inbound. A master slot carries one only when its
	// pool is exactly that subscription. ExitOnly marks a slot no master
	// owns: Master is then just its owner label ExitOwner(sub), which
	// shortlist, timeline and strategy state key by, and SlotMasters
	// returns nothing — no dialer outbound, no chain probes.
	Exits    []SlotExit
	ExitOnly bool
}

// SlotExit is a subscription a slot serves as a rule exit.
type SlotExit struct {
	Sub   string
	SubID int64
}

// ExitOwner is the owner label of an exit-only slot for subscription sub.
// It can't collide with an entry name: ':' is not in the entry charset.
func ExitOwner(sub string) string { return "sub:" + normalizeName(sub) }

// ProxyNames are the hidden proxy-store names whose connections ride this
// slot: every master's _xray_ row and every exit's _xsub_ row.
func (s DialerSlot) ProxyNames() []string {
	var out []string
	for _, m := range s.SlotMasters() {
		out = append(out, InternalProxyName(m))
	}
	for _, e := range s.Exits {
		out = append(out, SubProxyName(e.SubID))
	}
	return out
}

// brokenSet returns Broken as a set; nil when empty.
func (s DialerSlot) brokenSet() map[string]bool {
	if len(s.Broken) == 0 {
		return nil
	}
	out := make(map[string]bool, len(s.Broken))
	for _, k := range s.Broken {
		out[k] = true
	}
	return out
}

// provenSet returns the Proven keys that are present, usable members (not
// in broken) as a set; nil when there are none, or when every usable member
// is proven — then the tier singles nothing out.
func (s DialerSlot) provenSet(broken map[string]bool) map[string]bool {
	if len(s.Proven) == 0 {
		return nil
	}
	want := make(map[string]bool, len(s.Proven))
	for _, k := range s.Proven {
		want[k] = true
	}
	out := map[string]bool{}
	usable := 0
	for _, m := range s.Members {
		if broken[m.Key] {
			continue
		}
		usable++
		if want[m.Key] {
			out[m.Key] = true
		}
	}
	if len(out) == 0 || len(out) == usable {
		return nil
	}
	return out
}

// Agile reports whether the pool runs the agile strategy.
func (s DialerSlot) Agile() bool { return s.Strategy == StrategyAgile }

// Manual reports whether the pool routes only through pinned members.
func (s DialerSlot) Manual() bool { return s.Strategy == StrategyManual }

// NeverParks reports whether the pool keeps every member loaded: agile
// pools follow nodes that come back, manual ones route only where told.
func (s DialerSlot) NeverParks() bool { return s.Agile() || s.Manual() }

// presentPreferred returns the Preferred keys that are still members, in
// order. A shortlist can name a member that has since been parked or left
// its pool; costing a tag that isn't there would do nothing, and naming it
// as the fallback would point the balancer at a missing outbound.
func (s DialerSlot) presentPreferred() []string {
	if len(s.Preferred) == 0 {
		return nil
	}
	have := make(map[string]bool, len(s.Members))
	for _, m := range s.Members {
		have[m.Key] = true
	}
	var out []string
	for _, k := range s.Preferred {
		if have[k] {
			out = append(out, k)
		}
	}
	return out
}

// SlotMasters returns every master wired to the slot, owner first.
// An exit-only slot has none: an empty slice, never nil — it reaches the UI
// as JSON (xray.active, health.pools), where null crashed the render.
func (s DialerSlot) SlotMasters() []string {
	if s.ExitOnly {
		return append([]string{}, s.Aliases...)
	}
	return append([]string{s.Master}, s.Aliases...)
}

// Slot tag / port helpers. A slot's member outbounds all share the
// SlotOutboundPrefix so the balancer selector and the shared observatory
// pick them up by prefix — the key to live add/remove without a reload.
func SlotInboundTag(i int) string     { return fmt.Sprintf("slot%d-in", i) }
func SlotBalancerTag(i int) string    { return fmt.Sprintf("slot%d-bal", i) }
func SlotOutboundPrefix(i int) string { return fmt.Sprintf("slot%d-out-", i) }
func SlotMemberTag(i int, key string) string {
	return SlotOutboundPrefix(i) + sanitizeTag(key)
}

// SlotMemberKey is SlotMemberTag's inverse: the member key a slot
// outbound tag carries, and false for any other tag.
func SlotMemberKey(tag string) (string, bool) {
	m := slotOutRe.FindStringSubmatch(tag)
	if m == nil || !strings.HasPrefix(tag, "slot") {
		return "", false
	}
	return m[1], true
}

// ChainProbeTag is the probe-only outbound that dials master's server
// through slot member key: a copy of the master's outbound whose
// dialerProxy is that one member instead of the slot's balancer. Only the
// probe inbound routes to it. It must not start with "slot" (the
// observatory's selector prefix) or contain a slot member tag.
func ChainProbeTag(slot int, master, key string) string {
	return fmt.Sprintf("chain%d.%s.%s", slot, sanitizeTag(master), sanitizeTag(key))
}

// DialerOutboundTag is the stable socks outbound a master's dialerProxy
// points at; it forwards to the slot's inbound → balancer.
func DialerOutboundTag(master string) string { return "dialer-" + normalizeName(master) }

// SlotPort maps a slot index to its loopback inbound port.
func SlotPort(i int) int { return SlotPortStart + i }

// DetectDialerCycle reports whether treating (selfID, selfName, selfDialer)
// as an entry — replacing the stored row with id selfID (use 0 on add) —
// creates a cycle in the master-dialer graph. Only xray: refs can loop
// (xraysub:/proxy: are leaves). Used to reject a dialer that would route an
// entry's transport through itself, directly or transitively.
func DetectDialerCycle(entries []Config, selfID int64, selfName, selfDialer string) bool {
	adj := make(map[string][]string, len(entries)+1)
	for _, c := range entries {
		if c.ID == selfID {
			continue // replaced by the proposed refs below
		}
		refs, err := ParseDialer(c.Dialer)
		if err != nil {
			continue
		}
		x, _, _ := RefsByKind(refs)
		adj[normalizeName(c.Name)] = x
	}
	self := normalizeName(selfName)
	srefs, _ := ParseDialer(selfDialer)
	sx, _, _ := RefsByKind(srefs)
	adj[self] = sx

	const (
		visiting = 1
		done     = 2
	)
	color := make(map[string]int, len(adj))
	var dfs func(n string) bool
	dfs = func(n string) bool {
		color[n] = visiting
		for _, m := range adj[n] {
			if color[m] == visiting {
				return true
			}
			if color[m] == 0 && dfs(m) {
				return true
			}
		}
		color[n] = done
		return false
	}
	return dfs(self)
}

// sanitizeTag keeps a member key safe as an xray tag suffix.
func sanitizeTag(key string) string {
	key = strings.ToLower(strings.TrimSpace(key))
	var b strings.Builder
	for _, r := range key {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

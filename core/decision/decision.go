// Package decision evaluates a domain name against the rule set and
// returns what the DNS proxy should do with the query.
package decision

import (
	"context"
	"net"
	"sync/atomic"

	"github.com/ehsan/em-wall/core/rules"
)

type Outcome int

const (
	OutcomeAllow Outcome = iota // resolve normally, default route
	OutcomeBlock                // return NXDOMAIN
	OutcomeRoute                // resolve, install per-host routes via Interface
)

func (o Outcome) String() string {
	switch o {
	case OutcomeAllow:
		return "allow"
	case OutcomeBlock:
		return "block"
	case OutcomeRoute:
		return "route"
	}
	return "unknown"
}

type Decision struct {
	Outcome   Outcome
	Interface string // only when OutcomeRoute
	RuleID    int64  // 0 if no rule matched
	Pattern   string // empty if no rule matched
}

// RuleSource is satisfied by *rules.Store. The engine takes the
// interface so tests can supply a static slice.
type RuleSource interface {
	List(ctx context.Context) ([]rules.Rule, error)
}

// InterfaceExpander resolves indirect Rule.Interface bindings into the
// literal form the routing layer understands. It is satisfied by
// *xray.Store (outbound sets), but the engine stays OS- and
// xray-agnostic: it only ever sees opaque strings.
//
// Expansions returns a rewrite map keyed by the FULL stored interface
// value; an interface absent from the map passes through unchanged.
//
// A binding that no longer resolves (deleted or disabled set) is simply
// left out of the map, so the raw reference survives into the routing
// layer. Nothing there recognizes it, so the rule fails closed
// (NXDOMAIN) instead of leaking its traffic out of the default route,
// and the unresolved name still shows up verbatim in the query log.
type InterfaceExpander interface {
	Expansions(ctx context.Context) (map[string]string, error)
}

// Engine decides outcomes for DNS queries. It caches the rule list
// in memory and is hot-path safe; call Reload after rule changes.
type Engine struct {
	src    RuleSource
	exp    InterfaceExpander
	onLoad func(ctx context.Context, raw []rules.Rule)
	cache  atomic.Pointer[rules.Index]
	mode   atomic.Int32 // Mode
}

// Mode is how much of the rule set applies: the daemon's power switch.
type Mode int32

const (
	// ModeOn: every rule applies.
	ModeOn Mode = iota
	// ModeBlocksOnly: block rules apply; route rules don't, so their
	// names resolve and connect directly (proxies bypassed).
	ModeBlocksOnly
	// ModeOff: no rule applies; em-wall is switched off without being
	// uninstalled.
	ModeOff
)

// SetMode sets how much of the rule set applies. In ModeOff Decide and
// DecideIP return a no-rule allow, so the DNS layer forwards every query
// untouched; in ModeBlocksOnly a route rule's match becomes that allow.
// Either way nothing installs a route.
func (e *Engine) SetMode(m Mode) { e.mode.Store(int32(m)) }

// Mode reports the current mode.
func (e *Engine) Mode() Mode { return Mode(e.mode.Load()) }

func New(src RuleSource) *Engine {
	e := &Engine{src: src}
	e.cache.Store(rules.NewIndex(nil))
	return e
}

// SetExpander installs an InterfaceExpander applied to every rule at
// Reload time. Call before the first Reload; passing nil disables
// expansion. Not safe to call concurrently with Reload.
func (e *Engine) SetExpander(exp InterfaceExpander) { e.exp = exp }

// SetOnReload installs a hook that sees the stored rule list (before any
// expansion) on every Reload, ahead of the new index going live. The daemon
// uses it to bring up the xray slot a newly bound subscription exit needs.
// The hook must not modify the slice. Call before the first Reload.
func (e *Engine) SetOnReload(f func(ctx context.Context, raw []rules.Rule)) { e.onLoad = f }

// Reload refreshes the cached rule list. Indirect interface bindings are
// resolved ONCE here rather than per query, so Decide stays a pure
// in-memory lookup and every downstream consumer of Decision.Interface
// (dnsproxy, proxytun, routing) only ever sees literal bindings.
func (e *Engine) Reload(ctx context.Context) error {
	list, err := e.src.List(ctx)
	if err != nil {
		return err
	}
	if e.onLoad != nil {
		e.onLoad(ctx, list)
	}
	if e.exp != nil {
		rewrite, err := e.exp.Expansions(ctx)
		if err != nil {
			return err
		}
		for i := range list {
			if v, ok := rewrite[list[i].Interface]; ok {
				list[i].Interface = v
			}
		}
	}
	// Compile once per reload: Decide runs for every DNS query and
	// DecideIP for every unmapped connection, and the index turns their
	// per-rule parse/normalize/split work into a few map lookups.
	e.cache.Store(rules.NewIndex(list))
	return nil
}

func (e *Engine) Decide(name string) Decision {
	mode := e.Mode()
	if mode == ModeOff {
		return Decision{Outcome: OutcomeAllow}
	}
	r := e.cache.Load().MostSpecific(name)
	if r == nil || (mode == ModeBlocksOnly && r.Action == rules.ActionRoute) {
		return Decision{Outcome: OutcomeAllow}
	}
	switch r.Action {
	case rules.ActionBlock:
		return Decision{Outcome: OutcomeBlock, RuleID: r.ID, Pattern: r.Pattern}
	case rules.ActionAllow:
		return Decision{Outcome: OutcomeAllow, RuleID: r.ID, Pattern: r.Pattern}
	case rules.ActionRoute:
		return Decision{Outcome: OutcomeRoute, Interface: r.Interface, RuleID: r.ID, Pattern: r.Pattern}
	}
	return Decision{Outcome: OutcomeAllow}
}

// DecideIP evaluates a destination IP against the IP/CIDR rule set. It is
// the IP-layer counterpart to Decide: the netstack TCP/UDP handler calls
// it when a connection arrives for an IP that has no DNS-time mapping, to
// learn whether that IP should be routed through a proxy. Domain rules are
// ignored here (see rules.MostSpecificIP).
func (e *Engine) DecideIP(ip net.IP) Decision {
	mode := e.Mode()
	if mode == ModeOff {
		return Decision{Outcome: OutcomeAllow}
	}
	r := e.cache.Load().MostSpecificIP(ip)
	if r == nil || (mode == ModeBlocksOnly && r.Action == rules.ActionRoute) {
		return Decision{Outcome: OutcomeAllow}
	}
	switch r.Action {
	case rules.ActionBlock:
		return Decision{Outcome: OutcomeBlock, RuleID: r.ID, Pattern: r.Pattern}
	case rules.ActionAllow:
		return Decision{Outcome: OutcomeAllow, RuleID: r.ID, Pattern: r.Pattern}
	case rules.ActionRoute:
		return Decision{Outcome: OutcomeRoute, Interface: r.Interface, RuleID: r.ID, Pattern: r.Pattern}
	}
	return Decision{Outcome: OutcomeAllow}
}

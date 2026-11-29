package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ehsan/em-wall/core/proxy"
	"github.com/ehsan/em-wall/core/xray"
)

// xrayLogFiles are the files xray writes when logDir is non-empty.
// Kept aligned with the log paths in core/xray.Generate.
var xrayLogFiles = []string{"em-wall-xray-access.log", "em-wall-xray-error.log"}

// xrayLogCapBytes is the hard cap on each xray log file. Every
// supervisor restart truncates these files (rewrites them from scratch)
// and a periodic checker rotates by restarting xray when either file
// crosses the cap. The cap is per-file, so the total disk footprint is
// at most 2× this value.
const xrayLogCapBytes = 50 * 1024 * 1024

// xraySupervisor owns the xray-core subprocess and the hidden
// proxy.Proxy rows the dnsproxy/proxytun layer uses to dial each
// entry's local SOCKS5 inbound.
//
// "Disabled" mode: when the xray binary isn't on disk (dev builds,
// failed install) the supervisor is constructed but never starts a
// subprocess. Reconcile() still syncs hidden proxy rows from the
// xray store so existing rules don't reference dangling names —
// they'll just fail to dial until the binary appears.
// xrayRecentLineCap is how many recent xray stdout/stderr lines the
// supervisor retains for the UI's diagnostic panel. Big enough to
// surface a startup crash with a few lines of context, small enough
// to stay in-process without log-file pressure.
const xrayRecentLineCap = 80

type xraySupervisor struct {
	binaryPath  string
	dataDir     string          // contains geoip.dat + geosite.dat
	runtimeDir  string          // generated config + scratch
	apiAddr     string          // xray API address; "" = apiServerAddr() (tests override)
	metricsAddr string          // xray metrics address; "" = xray.MetricsPort (tests override)
	parker      *nodeParker     // parks pool nodes that stay dead; nil parks nothing
	shortlist   *slotShortlist  // best members per slot, from observatory data; nil = leastLoad alone
	timeline    *poolTimeline   // recent per-node pool health, for the health view; nil records nothing
	agile       *agilePicker    // agile pools' current picks (xray_strategy.go); nil = none
	paths       *pathProber     // real-path verdicts on pool members (xray_pathprobe.go); nil = none
	auto        *autoClassifier // auto pools' stable/agile verdicts; nil = always stable
	noPins      map[string]bool // manual pools already warned for having no pinned node; under mu
	lastDecide  time.Time       // last park/shortlist round; touched only by PollNodeHealth
	// masterStanding reports each master's set-ranking verdict by
	// lower-case name, for the timeline; nil = not measured. Set once in
	// main before the health poll starts.
	masterStanding func() map[string]masterStanding
	// ruleExits returns the subscription names (lower-case) an enabled rule
	// routes through as an exit (xraysub:NAME); nil = none. Set once in
	// main before the first Reconcile.
	ruleExits  func(ctx context.Context) map[string]bool
	routes     *routeKeys // route keys published for the proxy tunnel; nil-safe
	live       *liveConns // open proxied connections, marked stale on a path change; nil-safe
	logDir     string     // where xray writes its own access/error logs
	xrayStore  *xray.Store
	proxyStore *proxy.Store
	logger     *log.Logger

	mu       sync.Mutex
	cmd      *exec.Cmd     // current child process, nil if none running
	waitCh   chan struct{} // closed by the watcher goroutine when cmd exits
	enabled  bool          // binary present at construction time
	version  string        // xray version string, captured once at startup
	tail     *xrayLineRing // last N stdout/stderr lines, surfaced via RecentLines
	lastExit string        // most recent unexpected exit description (empty until one happens)

	// running is the config the live process currently reflects — what it
	// was started with, advanced by every successful live apply. Reconcile
	// diffs against it to change the process without restarting it.
	running []byte
	// loadedSlots are the dialer slots in running, for balancer queries.
	loadedSlots []xray.DialerSlot
	// Counters for the health view: restarts of a RUNNING process (each one
	// dropped every connection) vs. changes applied live.
	restarts    int
	liveApplies int
}

// newXraySupervisor probes the binary and returns a supervisor in
// either enabled or disabled mode. Either way callers can invoke
// Reconcile/Stop/Version without nil checks.
func newXraySupervisor(binary, dataDir, runtimeDir, logDir string, xs *xray.Store, ps *proxy.Store, logger *log.Logger) *xraySupervisor {
	sup := &xraySupervisor{
		binaryPath: binary,
		dataDir:    dataDir,
		runtimeDir: runtimeDir,
		logDir:     logDir,
		xrayStore:  xs,
		proxyStore: ps,
		logger:     logger,
		tail:       newXrayLineRing(xrayRecentLineCap),
		parker:     newNodeParker(),
		shortlist:  newSlotShortlist(),
		timeline:   newPoolTimeline(),
		agile:      newAgilePicker(),
		paths:      newPathProber(),
		auto:       newAutoClassifier(),
	}
	if fi, err := os.Stat(binary); err == nil && !fi.IsDir() {
		sup.enabled = true
		if v, err := xray.Version(binary); err == nil {
			sup.version = v
			logger.Printf("xray supervisor: %s", v)
		}
	} else {
		logger.Printf("xray supervisor: binary %s not found — xray:NAME rules will fail to dial", binary)
	}
	sweepOrphanXray(binary, logger)
	return sup
}

// sweepOrphanXray kills em-wall-xray processes left behind by a
// previous daemon that died without running Stop() — SIGKILL from
// launchd, a crash, a panic. restartLocked starts the child with
// Setpgid so our signals don't hit caller-spawned siblings, which
// also means the child outlives its parent: nothing reaps it, and it
// keeps holding the SOCKS5 inbound ports the fresh config wants plus
// a slow trickle of CPU. Orphans accumulate one per unclean restart.
//
// Called from newXraySupervisor, where the daemon owns no xray child
// yet — so every live process with this name is by definition stale.
// Runs even in disabled mode: the binary can be uninstalled while its
// last process is still running.
func sweepOrphanXray(binary string, logger *log.Logger) {
	name := filepath.Base(binary)
	if name == "" || name == "." || name == string(filepath.Separator) {
		return
	}
	out, err := exec.Command("/usr/bin/pgrep", "-x", name).Output()
	if err != nil {
		// pgrep exits 1 when nothing matched — the common, healthy case.
		return
	}
	self := os.Getpid()
	for _, field := range strings.Fields(string(out)) {
		pid, err := strconv.Atoi(field)
		if err != nil || pid <= 1 || pid == self {
			continue
		}
		// Stale proxy with nothing to flush: SIGKILL rather than a
		// SIGTERM grace period we cannot waitpid() on (not our child).
		if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
			logger.Printf("xray supervisor: orphan pid=%d kill failed: %v", pid, err)
			continue
		}
		// Kill is asynchronous; wait for the pid to go away so the
		// first restartLocked isn't racing it for the same ports.
		for i := 0; i < 20 && syscall.Kill(pid, 0) == nil; i++ {
			time.Sleep(50 * time.Millisecond)
		}
		logger.Printf("xray supervisor: killed orphan pid=%d", pid)
	}
}

// Enabled reports whether the binary was on disk at construction —
// the UI uses this to decide whether to gray out the Xray panel.
func (s *xraySupervisor) Enabled() bool { return s.enabled }

// Version returns the cached `xray version` first line (empty when
// disabled or the probe failed).
func (s *xraySupervisor) Version() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.version
}

// Running reports whether the xray subprocess is currently alive.
// False when the supervisor is disabled, hasn't started one yet, or
// the last process exited (crash or graceful).
func (s *xraySupervisor) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cmd != nil
}

// RecentLines returns the most recent xray stdout/stderr lines (up
// to xrayRecentLineCap), oldest first. Surfaces startup crashes to
// the UI without making the user open the system log.
func (s *xraySupervisor) RecentLines() []string {
	if s.tail == nil {
		return nil
	}
	return s.tail.Snapshot()
}

// LastExit returns a one-line description of the most recent
// unexpected exit (empty until one happens). Useful when xray
// crashed and Running()==false — pairs with RecentLines() for the
// "why".
func (s *xraySupervisor) LastExit() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastExit
}

// Reconcile syncs hidden proxy rows, regenerates the xray config, and
// (re)starts the subprocess if there are enabled entries. Idempotent;
// safe to call after every Add/Update/Delete IPC. Always syncs the
// proxy rows even when disabled — so that switching modes (binary
// arrives later, user toggles a row) doesn't leave dangling state.
func (s *xraySupervisor) Reconcile(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := s.xrayStore.List(ctx)
	if err != nil {
		return fmt.Errorf("xray supervisor: list: %w", err)
	}

	if !s.enabled {
		s.routes.set(xrayRouteKeys(entries, nil))
		return s.syncProxies(ctx, entries, nil)
	}

	slots, err := s.resolveDialerSlots(ctx, entries)
	if err != nil {
		return fmt.Errorf("xray supervisor: resolve dialer slots: %w", err)
	}
	probes := s.exitProbes(ctx)

	// xray runs for an enabled entry, and also for subscriptions alone: a
	// subscription exit is a slot, and measuring a subscription's exits
	// (xray_subexit.go) needs its probe outbounds loaded.
	hasEnabled := len(slots) > 0 || len(probes) > 0
	for _, e := range entries {
		if e.Enabled {
			hasEnabled = true
			break
		}
	}
	if !hasEnabled {
		s.stopLocked()
		s.loadedSlots = nil
		s.routes.set(xrayRouteKeys(entries, nil))
		return s.syncProxies(ctx, entries, nil)
	}
	s.routes.set(xrayRouteKeys(entries, slots))
	publishSubExitLabels(slots)
	// Hidden rows are written before the process is changed: a row for a
	// slot that isn't up yet only fails a dial, which the rule's caller
	// sees as an ordinary failure, the same as during a restart.
	if err := s.syncProxies(ctx, entries, slots); err != nil {
		return err
	}

	routing, err := s.xrayStore.GetRoutingRules(ctx)
	if err != nil {
		return fmt.Errorf("xray supervisor: get routing rules: %w", err)
	}
	cfg, err := xray.Generate(entries, xray.GenerateOptions{
		LogDir:       s.logDir,
		RoutingRules: routing,
		DialerSlots:  slots,
		ExitProbes:   probes,
	})
	if err != nil {
		return fmt.Errorf("xray supervisor: generate: %w", err)
	}
	if err := os.MkdirAll(s.runtimeDir, 0o755); err != nil {
		return fmt.Errorf("xray supervisor: mkdir runtime: %w", err)
	}
	cfgPath := filepath.Join(s.runtimeDir, "config.json")
	if err := os.WriteFile(cfgPath, cfg, 0o644); err != nil {
		return fmt.Errorf("xray supervisor: write config: %w", err)
	}

	// Restarting kills every live connection through every entry at once,
	// so a running process is brought to the new config through the API
	// whenever the change allows it (see xray_live.go) — only a structural
	// change, or an API failure, falls through to a restart. Reconcile is
	// called on every settings write, subscription refresh and group sync;
	// most of those change nothing and cost nothing here.
	if s.cmd != nil && s.running != nil {
		if bytes.Equal(s.running, cfg) {
			s.loadedSlots = slots
			return nil
		}
		if plan, ok := s.applyLive(ctx, cfg); ok {
			if n := s.live.markStale(changedPathEntries(plan, s.loadedSlots)); n > 0 {
				s.logger.Printf("xray supervisor: %d open connection(s) were on a changed path — closing any that stall", n)
			}
			s.running = cfg
			s.loadedSlots = slots
			return nil
		}
	}

	if err := s.restartLocked(cfgPath); err != nil {
		return err
	}
	s.running = cfg
	s.loadedSlots = slots
	return nil
}

// applyLive tries to bring the running process to cfg without a restart.
// It reports whether that succeeded; on false the caller restarts, which
// converges from whatever state a partial apply left behind.
func (s *xraySupervisor) applyLive(ctx context.Context, cfg []byte) (livePlan, bool) {
	oldLC, err := parseLiveConfig(s.running)
	if err != nil {
		s.logger.Printf("xray supervisor: live apply: parse running config: %v — restarting", err)
		return livePlan{}, false
	}
	newLC, err := parseLiveConfig(cfg)
	if err != nil {
		s.logger.Printf("xray supervisor: live apply: parse new config: %v — restarting", err)
		return livePlan{}, false
	}
	plan := planLive(oldLC, newLC)
	if plan.restart {
		s.logger.Printf("xray supervisor: structural config change — restarting")
		return livePlan{}, false
	}
	if plan.empty() {
		return plan, true
	}
	if err := s.applyLiveLocked(ctx, plan, cfg); err != nil {
		s.logger.Printf("xray supervisor: live apply failed: %v — restarting", err)
		return livePlan{}, false
	}
	s.liveApplies++
	s.logger.Printf("xray supervisor: applied live (outbounds -%d +%d, inbounds -%d +%d, routing %v)",
		len(plan.rmOut), len(plan.addOut), len(plan.rmIn), len(plan.addIn), plan.routing)
	return plan, true
}

// resolveDialerSlots turns every enabled master entry (one with a
// non-empty Dialer) into a fully-resolved DialerSlot: the referenced
// nodes are looked up now (xray entries by name, subscription active
// nodes, proxies as synth outbounds) and become the slot's balancer
// members. Slot indices are assigned by sorted master name for
// determinism. A master whose dialer currently resolves to zero
// reachable members gets no slot — its outbound then routes directly
// until a refresh populates the pool (next reconcile picks it up).
func (s *xraySupervisor) resolveDialerSlots(ctx context.Context, entries []xray.Config) ([]xray.DialerSlot, error) {
	byName := make(map[string]xray.Config, len(entries))
	var masters []xray.Config
	for _, e := range entries {
		byName[strings.ToLower(e.Name)] = e
		if e.Enabled && strings.TrimSpace(e.Dialer) != "" {
			masters = append(masters, e)
		}
	}
	sort.Slice(masters, func(i, j int) bool { return masters[i].Name < masters[j].Name })

	// Masters whose dialers name the same refs share one slot (see
	// DialerSlot.Aliases). The grouping key is the sorted ref list, so it
	// only changes when a Dialer field does — routine node churn moves the
	// members of a shared slot, never the aliasing itself.
	var slots []xray.DialerSlot
	slotByKey := make(map[string]int) // dialer key → index into slots
	b := slotBuild{
		parked: s.parker.parked(),
		known:  map[string]bool{},
		noPins: map[string]bool{},
	}
	for _, m := range masters {
		refs, err := xray.ParseDialer(m.Dialer)
		if err != nil {
			s.logger.Printf("xray supervisor: master %q has invalid dialer %q: %v", m.Name, m.Dialer, err)
			continue
		}
		key := dialerGroupKey(refs)
		if i, ok := slotByKey[key]; ok {
			slots[i].Aliases = append(slots[i].Aliases, m.Name)
			continue
		}
		if len(slots) >= xray.SlotCount {
			s.logger.Printf("xray supervisor: dialers exceed slot pool of %d — %q and later route direct",
				xray.SlotCount, m.Name)
			break
		}
		slot, ok, err := s.buildSlot(ctx, &b, "master "+strconv.Quote(m.Name), m.Name, refs, key, len(slots), byName)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		slotByKey[key] = len(slots)
		slots = append(slots, slot)
	}

	// Subscriptions used as a rule exit (docs/xray-sub-exit.md), after the
	// masters so master slot indices never move for them. A master whose
	// pool is exactly the subscription serves it; otherwise it gets an
	// exit-only slot of its own.
	for _, ex := range s.exitSubs(ctx) {
		ref := []xray.DialerRef{{Kind: xray.DialerKindXraysub, Name: ex.Sub}}
		key := dialerGroupKey(ref)
		if i, ok := slotByKey[key]; ok {
			slots[i].Exits = append(slots[i].Exits, ex)
			continue
		}
		if len(slots) >= xray.SlotCount {
			s.logger.Printf("xray supervisor: slot pool of %d full — subscription exit %q has no slot (its rules fail closed)",
				xray.SlotCount, ex.Sub)
			break
		}
		owner := xray.ExitOwner(ex.Sub)
		slot, ok, err := s.buildSlot(ctx, &b, "subscription exit "+strconv.Quote(ex.Sub), owner, ref, key, len(slots), byName)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		slot.ExitOnly = true
		slot.Exits = []xray.SlotExit{ex}
		slotByKey[key] = len(slots)
		slots = append(slots, slot)
	}

	// After the loops: aliases join a slot after it was built, and a member
	// that can't carry an alias is as broken for the slot as for its owner
	// (and proven only once it has carried every master on the slot).
	for i := range slots {
		slots[i].Broken = s.paths.broken(slots[i])
		slots[i].Proven = s.paths.proven(slots[i])
	}
	s.parker.retain(b.known)
	s.noPins = b.noPins
	s.logStrategyChanges(s.loadedSlots, slots)
	return slots, nil
}

// slotBuild is resolveDialerSlots' per-round state shared by every slot.
type slotBuild struct {
	parked map[string]bool
	known  map[string]bool // every resolved member, parked or not
	noPins map[string]bool // manual pools with no pin in them this round
}

// buildSlot resolves one pool — refs, grouped under key — into a slot owned
// by owner (a master's name, or an exit-only slot's xray.ExitOwner label).
// ok=false: the pool has no reachable member right now.
func (s *xraySupervisor) buildSlot(ctx context.Context, b *slotBuild, what, owner string, refs []xray.DialerRef, key string, idx int, byName map[string]xray.Config) (xray.DialerSlot, bool, error) {
	members, err := s.resolveDialerMembers(ctx, refs, byName)
	if err != nil {
		return xray.DialerSlot{}, false, err
	}
	for _, mb := range members {
		b.known[mb.Key] = true
	}
	strategy, auto := s.poolStrategy(ctx, key, refs)
	var pinned []string
	if strategy == xray.StrategyManual {
		if pinned = s.poolPins(ctx, refs, members); len(pinned) == 0 {
			if !s.noPins[key] {
				s.logger.Printf("xray supervisor: %s: manual pool has no pinned node in it — running it stable until one is pinned", what)
			}
			b.noPins[key] = true
			strategy = xray.StrategyStable
		}
	}
	switch strategy {
	case xray.StrategyManual:
		members = onlyKeys(members, pinned)
	case xray.StrategyAgile:
		// Agile follows nodes that come back: nothing stays parked.
		var back []string
		for _, mb := range members {
			if b.parked[mb.Key] {
				back = append(back, mb.Key)
			}
		}
		if len(back) > 0 {
			s.parker.forget(back)
			s.logger.Printf("xray supervisor: %s: agile pool — %d parked node(s) back in the pool", what, len(back))
		}
	default:
		members = withoutParked(members, b.parked)
	}
	if len(members) == 0 {
		s.logger.Printf("xray supervisor: %s has no reachable members yet — routing direct", what)
		return xray.DialerSlot{}, false, nil
	}
	slot := xray.DialerSlot{
		Master:   owner,
		Index:    idx,
		Members:  members,
		PoolKey:  key,
		Strategy: strategy,
		Auto:     auto,
		Pinned:   pinned,
	}
	switch strategy {
	case xray.StrategyAgile:
		if pk, ok := s.agile.get(key); ok {
			slot.Preferred, slot.Expected, slot.Fallback = pk.active, len(pk.active), pk.spare
		}
	case xray.StrategyStable:
		slot.Preferred = s.shortlist.preferred(owner, members)
	}
	return slot, true, nil
}

// exitSubs lists the enabled subscriptions an enabled rule routes through
// (xraysub:NAME), sorted by name. Nil-safe on a supervisor built without
// the rule hook (tests).
func (s *xraySupervisor) exitSubs(ctx context.Context) []xray.SlotExit {
	if s.ruleExits == nil {
		return nil
	}
	names := s.ruleExits(ctx)
	if len(names) == 0 {
		return nil
	}
	subs, err := s.xrayStore.ListSubs(ctx)
	if err != nil {
		return nil
	}
	var out []xray.SlotExit
	for _, sub := range subs {
		if sub.Enabled && names[strings.ToLower(sub.Name)] {
			out = append(out, xray.SlotExit{Sub: strings.ToLower(sub.Name), SubID: sub.ID})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sub < out[j].Sub })
	return out
}

// dialerGroupKey identifies a dialer by the set of refs it names, ignoring
// order: the balancer picks by health, not by position, so two masters
// listing the same refs differently are served by the same slot.
func dialerGroupKey(refs []xray.DialerRef) string {
	parts := make([]string, len(refs))
	for i, r := range refs {
		parts[i] = r.Kind + ":" + r.Name
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

// resolveDialerMembers expands a master's dialer refs into concrete
// member outbounds, deduped by stable key. xray refs pull the named
// entry's outbound (skipped if missing/disabled); xraysub refs pull the
// subscription's active nodes; proxy refs synthesize a socks/http
// outbound.
func (s *xraySupervisor) resolveDialerMembers(ctx context.Context, refs []xray.DialerRef, byName map[string]xray.Config) ([]xray.DialerMember, error) {
	seen := make(map[string]bool)
	var out []xray.DialerMember
	add := func(key, ob string) {
		if key == "" || strings.TrimSpace(ob) == "" || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, xray.DialerMember{Key: key, Outbound: json.RawMessage(ob)})
	}
	for _, r := range refs {
		switch r.Kind {
		case xray.DialerKindXray:
			if e, ok := byName[r.Name]; ok && e.Enabled {
				add("xray-"+r.Name, e.Outbound)
			}
		case xray.DialerKindXraysub:
			nodes, err := s.xrayStore.ActiveNodesForSubs(ctx, []string{r.Name})
			if err != nil {
				return nil, err
			}
			for _, n := range nodes {
				add(n.Fingerprint, n.Outbound)
			}
		case xray.DialerKindProxy:
			p, err := s.proxyStore.GetByName(ctx, r.Name)
			if err != nil {
				continue
			}
			if ob, oerr := proxyToOutbound(p); oerr == nil {
				add("proxy-"+r.Name, ob)
			}
		}
	}
	return out, nil
}

// proxyToOutbound renders a user proxy as an xray socks/http outbound
// JSON block so it can join a dialer balancer.
func proxyToOutbound(p proxy.Proxy) (string, error) {
	server := map[string]any{"address": p.Host, "port": p.Port}
	if p.Username != "" || p.Password != "" {
		server["users"] = []any{map[string]any{"user": p.Username, "pass": p.Password}}
	}
	var proto string
	switch p.Protocol {
	case proxy.ProtocolSOCKS5:
		proto = "socks"
	case proxy.ProtocolHTTP:
		proto = "http"
	default:
		return "", fmt.Errorf("unsupported proxy protocol %q", p.Protocol)
	}
	b, err := json.Marshal(map[string]any{
		"protocol": proto,
		"settings": map[string]any{"servers": []any{server}},
	})
	return string(b), err
}

// syncProxies aligns hidden proxy.Proxy rows (_xray_*) with the
// current set of enabled xray entries: add missing rows, update ports
// that drifted, remove rows for entries the user deleted.
//
// Subscription exits get a _xsub_ID row pointing at their slot's inbound,
// for as long as the slot exists; without one the rule's proxy lookup
// fails and it fails closed.
func (s *xraySupervisor) syncProxies(ctx context.Context, entries []xray.Config, slots []xray.DialerSlot) error {
	want := make(map[string]proxy.Proxy, len(entries))
	for _, sl := range slots {
		for _, ex := range sl.Exits {
			name := xray.SubProxyName(ex.SubID)
			want[name] = proxy.Proxy{
				Name:     name,
				Protocol: proxy.ProtocolSOCKS5,
				Host:     "127.0.0.1",
				Port:     xray.SlotPort(sl.Index),
			}
		}
	}
	for _, e := range entries {
		// Disabled entries still get a proxy row so a rule referencing
		// them resolves successfully at decision time — the dial will
		// fail (nothing listening on the port) and the user sees a
		// connection error, which is the right signal that they
		// disabled it on purpose.
		want[xray.InternalProxyName(e.Name)] = proxy.Proxy{
			Name:     xray.InternalProxyName(e.Name),
			Protocol: proxy.ProtocolSOCKS5,
			Host:     "127.0.0.1",
			Port:     e.SocksPort,
		}
	}

	existing, err := s.proxyStore.List(ctx)
	if err != nil {
		return err
	}
	have := make(map[string]proxy.Proxy)
	for _, p := range existing {
		if xray.IsInternalProxyName(p.Name) {
			have[p.Name] = p
		}
	}

	for name, w := range want {
		cur, ok := have[name]
		if !ok {
			if _, err := s.proxyStore.Add(ctx, w); err != nil && !errors.Is(err, proxy.ErrDuplicate) {
				return fmt.Errorf("xray supervisor: add hidden proxy %q: %w", name, err)
			}
			continue
		}
		if cur.Port != w.Port || cur.Host != w.Host || cur.Protocol != w.Protocol {
			w.ID = cur.ID
			if err := s.proxyStore.Update(ctx, w); err != nil {
				return fmt.Errorf("xray supervisor: update hidden proxy %q: %w", name, err)
			}
		}
	}
	for name, p := range have {
		if _, keep := want[name]; !keep {
			if err := s.proxyStore.Delete(ctx, p.ID); err != nil {
				return fmt.Errorf("xray supervisor: delete hidden proxy %q: %w", name, err)
			}
		}
	}
	return nil
}

// restartLocked stops any running xray process, truncates the log
// files (so each restart starts from a clean slate — explicit user
// requirement), then starts a fresh xray against cfgPath. Caller
// holds s.mu.
func (s *xraySupervisor) restartLocked(cfgPath string) error {
	if s.cmd != nil {
		s.restarts++
	}
	s.stopLocked()
	s.truncateLogsLocked()

	cmd := exec.Command(s.binaryPath, "run", "-config", cfgPath)
	cmd.Env = append(os.Environ(),
		"XRAY_LOCATION_ASSET="+s.dataDir,
	)
	cmd.Stdout = &xrayLogWriter{logger: s.logger, prefix: "xray: ", ring: s.tail}
	cmd.Stderr = cmd.Stdout
	// New process group so signals we send don't accidentally hit any
	// caller-spawned siblings.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("xray supervisor: start: %w", err)
	}

	done := make(chan struct{})
	s.cmd = cmd
	s.waitCh = done

	go func(c *exec.Cmd, done chan struct{}) {
		err := c.Wait()
		close(done)
		s.mu.Lock()
		defer s.mu.Unlock()
		// Only log as unexpected if stopLocked hasn't already cleared
		// s.cmd — otherwise this exit is the one stopLocked asked for.
		if s.cmd == c {
			msg := "process exited unexpectedly"
			if err != nil {
				msg += ": " + err.Error()
			}
			s.logger.Printf("xray supervisor: %s", msg)
			s.lastExit = msg
			s.cmd = nil
			s.waitCh = nil
		}
	}(cmd, done)

	s.logger.Printf("xray supervisor: started, pid=%d, config=%s", cmd.Process.Pid, cfgPath)
	return nil
}

// stopLocked sends SIGTERM, waits up to 2s, then SIGKILL. Caller
// holds s.mu. No-op if nothing is running.
func (s *xraySupervisor) stopLocked() {
	if s.cmd == nil {
		return
	}
	cmd, done := s.cmd, s.waitCh
	s.cmd = nil
	s.waitCh = nil

	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
	s.logger.Printf("xray supervisor: stopped pid=%d", cmd.Process.Pid)
}

// Counters returns restarts of a running process and live applies since
// the daemon started.
func (s *xraySupervisor) Counters() (restarts, liveApplies int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.restarts, s.liveApplies
}

// Stop tears down the subprocess. Hidden proxy rows are intentionally
// NOT cleared — they're persistent state, not runtime state, so a
// daemon restart picks them up via Reconcile.
func (s *xraySupervisor) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
}

// truncateLogsLocked rewrites each xray log file to zero bytes.
// Called from restartLocked so every restart starts logging from
// scratch (user requirement: "if I restart xray it should rewrite
// that file again"). xray opens its log files with O_APPEND, so
// writes after this truncation correctly resume at offset 0.
//
// Missing files are not an error — the first start hasn't created
// them yet, or the log dir was wiped between runs.
func (s *xraySupervisor) truncateLogsLocked() {
	if s.logDir == "" {
		return
	}
	for _, name := range xrayLogFiles {
		p := filepath.Join(s.logDir, name)
		if err := os.Truncate(p, 0); err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.logger.Printf("xray supervisor: truncate %s: %v", p, err)
		}
	}
}

// RotateLogsIfTooLarge truncates xray's log files in place once either
// has crossed xrayLogCapBytes. Called periodically from main.go's watcher
// goroutine. No-op when disabled or when no logs are configured.
//
// It must never restart xray: a restart drops every live connection
// through every entry, and a busy observatory (a pool with dead nodes
// warns on every failed ping) fills the cap in about a day — so rotating
// by restart turned a log-size housekeeping tick into a daily outage.
// Truncating is enough on its own: xray opens its logs with O_APPEND, so
// its next write lands at the new end of the file.
func (s *xraySupervisor) RotateLogsIfTooLarge() {
	if !s.enabled || s.logDir == "" {
		return
	}
	over := false
	for _, name := range xrayLogFiles {
		fi, err := os.Stat(filepath.Join(s.logDir, name))
		if err == nil && fi.Size() > xrayLogCapBytes {
			over = true
			break
		}
	}
	if !over {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logger.Printf("xray supervisor: log files exceeded %d bytes — truncating", xrayLogCapBytes)
	s.truncateLogsLocked()
}

// xrayLogWriter splits xray's stdout/stderr into lines, re-prints
// each through the daemon logger with a prefix, and (when ring is
// non-nil) appends the raw line to a ring buffer so the UI can show
// recent output without scraping the daemon log.
type xrayLogWriter struct {
	logger *log.Logger
	prefix string
	ring   *xrayLineRing
	mu     sync.Mutex
	buf    []byte
}

var _ io.Writer = (*xrayLogWriter)(nil)

func (w *xrayLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			break
		}
		line := string(w.buf[:i])
		w.logger.Printf("%s%s", w.prefix, line)
		if w.ring != nil {
			w.ring.Push(line)
		}
		w.buf = w.buf[i+1:]
	}
	return len(p), nil
}

// xrayLineRing is a small fixed-capacity ring buffer of strings,
// safe for one writer (the xrayLogWriter) and many concurrent
// snapshot readers (the IPC handler). Snapshot copies, so callers
// don't need to hold any lock.
type xrayLineRing struct {
	mu   sync.Mutex
	buf  []string
	cap  int
	head int // index of the next slot to write
	full bool
}

func newXrayLineRing(capacity int) *xrayLineRing {
	if capacity <= 0 {
		capacity = 1
	}
	return &xrayLineRing{cap: capacity, buf: make([]string, capacity)}
}

func (r *xrayLineRing) Push(line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf[r.head] = line
	r.head = (r.head + 1) % r.cap
	if r.head == 0 {
		r.full = true
	}
}

// Snapshot returns the buffered lines oldest-first.
func (r *xrayLineRing) Snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.full {
		out := make([]string, r.head)
		copy(out, r.buf[:r.head])
		return out
	}
	out := make([]string, 0, r.cap)
	out = append(out, r.buf[r.head:]...)
	out = append(out, r.buf[:r.head]...)
	return out
}

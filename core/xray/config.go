package xray

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// GenerateOptions tunes the composite config built by Generate.
//
//   - LogDir, when non-empty, is where xray will write its access/error
//     logs (XRAY_LOCATION_ASSET-style — both files end up under here).
//   - RoutingRules, when non-empty, is a raw JSON ARRAY of routing-rule
//     objects (must pass ValidateRoutingRules upstream). The user
//     supplies it via the Xray panel's routing editor. These rules are
//     PREPENDED to the per-entry inbound→outbound pairs so they take
//     precedence (xray evaluates rules top-to-bottom; first match wins).
type GenerateOptions struct {
	LogDir       string
	RoutingRules string

	// DialerSlots, when non-empty, emits a per-master leastLoad balancer
	// slot for each entry (see dialer.go). Each master entry's outbound
	// gains streamSettings.sockopt.dialerProxy pointing at its dialer
	// socks outbound → slot inbound → balancer over the slot members. A
	// single top-level burst observatory (prefix ObservatorySelectorPrefix)
	// feeds every slot's leastLoad strategy.
	DialerSlots []DialerSlot
	// Burst-observatory probe tuning; empty/zero falls back to the
	// Default* probe constants. Only emitted when DialerSlots is non-empty.
	ObservatoryProbeURL string
	ObservatoryInterval string
	ObservatorySampling int
	ObservatoryTimeout  string

	// ExitProbes are subscription nodes the daemon measures the exit IP of
	// (docs/xray-sub-exit.md): each becomes an outbound tagged ExitProbeTag,
	// reachable only through the probe inbound. Never selected by a
	// balancer or pinged by the observatory (the tag doesn't start "slot").
	ExitProbes []ExitProbe
}

// ExitProbe is one subscription node to emit as a probe-only outbound.
type ExitProbe struct {
	SubID    int64
	Key      string // node fingerprint
	Outbound json.RawMessage
}

// ExitProbeTag is the probe-only outbound tag for node key of subscription
// subID. Must never start with "slot" (the observatory's selector).
func ExitProbeTag(subID int64, key string) string {
	return "xexit-" + strconv.FormatInt(subID, 10) + "-" + sanitizeTag(key)
}

// slotBalancerExpected is how many best-ranked members a dialer slot's
// leastLoad balancer spreads connections over (see Generate).
const slotBalancerExpected = 2

// SlotShortlistSize is how many members the daemon's shortlist names per
// slot: exactly the balancer's spread, so the shortlist decides which
// members carry traffic and leastLoad only steps outside it on failure.
const SlotShortlistSize = slotBalancerExpected

// SlotBalancerTolerance is the failure fraction of a node's observatory
// window above which leastLoad stops choosing it. Without it (xray's
// default 0 disables the check) a node that lost two of its last three
// pings stayed eligible as long as its one good ping was steady. With the
// DefaultProbeSampling window of six this drops a node at four failures.
// Not lower: on a lossy uplink every node loses two or three pings in six
// (measured on the dev machine, direct pings), and a tolerance that
// excludes all of them collapses the balancer onto its single fallback.
const SlotBalancerTolerance = 0.5

// slotDemotedCost is the leastLoad cost given to members outside the
// daemon's shortlist. xray multiplies a node's RTT deviation by the square
// root of its cost before sorting, so this is a ×10⁶ penalty: any
// shortlisted member that is alive and within tolerance sorts ahead of every
// demoted one, and a demoted member is still picked — best-deviation first —
// the moment a shortlisted one drops out. It stays a ranking, never an
// exclusion. (Deviations are at most the ping timeout, ~5e9ns; ×10⁶ keeps
// xray's float→Duration conversion far from overflow.)
const slotDemotedCost = 1e12

// slotUnprovenCost ranks a usable member the path prober hasn't seen carry
// the slot's masters behind every proven one (DialerSlot.Proven), demoted
// or not, and ahead of broken members (sqrt: ×10⁷).
const slotUnprovenCost = 1e14

// slotBrokenCost ranks a member the daemon's path prober caught failing
// behind even the demoted ones (sqrt: ×10⁸, still far from overflow at a
// 5e9ns deviation).
const slotBrokenCost = 1e16

// Generate produces a full xray-core JSON config from entries.
//
// For each enabled entry the config gets:
//   - one SOCKS5 inbound bound to 127.0.0.1:SocksPort, tag "in-NAME"
//   - the user's outbound JSON with tag forced to "out-NAME"
//   - a routing rule pinning in-NAME → out-NAME (appended after any
//     user rules so the user's geosite/geoip/etc. rules win first).
//
// Two extra outbounds are ALWAYS present so user routing rules have
// somewhere to send traffic: TagDirect (freedom protocol — passes
// through unchanged) and TagBlock (blackhole — drops the connection).
//
// Output is deterministic (entries sorted by name) so a no-op config
// reload doesn't write a churn-different file.
func Generate(entries []Config, opt GenerateOptions) ([]byte, error) {
	sorted := make([]Config, 0, len(entries))
	for _, e := range entries {
		if !e.Enabled {
			continue
		}
		sorted = append(sorted, e)
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })

	type inbound struct {
		Tag      string         `json:"tag"`
		Listen   string         `json:"listen"`
		Port     int            `json:"port"`
		Protocol string         `json:"protocol"`
		Settings map[string]any `json:"settings"`
	}
	type cfg struct {
		Log              map[string]any    `json:"log,omitempty"`
		API              json.RawMessage   `json:"api,omitempty"`
		Policy           json.RawMessage   `json:"policy,omitempty"`
		Metrics          json.RawMessage   `json:"metrics,omitempty"`
		Stats            json.RawMessage   `json:"stats,omitempty"`
		Inbounds         []inbound         `json:"inbounds"`
		Outbounds        []json.RawMessage `json:"outbounds"`
		BurstObservatory json.RawMessage   `json:"burstObservatory,omitempty"`
		Routing          struct {
			DomainStrategy string            `json:"domainStrategy"`
			Rules          []json.RawMessage `json:"rules"`
			Balancers      []json.RawMessage `json:"balancers,omitempty"`
		} `json:"routing"`
	}

	// Index masters so the entry loop can inject sockopt.dialerProxy.
	masters := make(map[string]DialerSlot, len(opt.DialerSlots))
	for _, s := range opt.DialerSlots {
		for _, m := range s.SlotMasters() {
			masters[normalizeName(m)] = s
		}
	}

	// Fragment settings by entry name: an entry's own dial, or for a master
	// its slot's members (see fragment.go). Each distinct setting in use
	// gets one freedom outbound, emitted after the slots.
	frags := map[string]Fragment{}
	for _, e := range sorted {
		if f, ok := ParseFragment(e.Fragment); ok {
			frags[normalizeName(e.Name)] = f
		}
	}
	usedFrags := map[string]Fragment{}

	// Each master's own outbound before its dialerProxy is set, for the
	// path prober's chain outbounds (see probeRoutes).
	masterObs := map[string][]byte{}

	out := cfg{Inbounds: []inbound{}, Outbounds: []json.RawMessage{}}
	if opt.LogDir != "" {
		out.Log = map[string]any{
			"loglevel": "warning",
			"access":   opt.LogDir + "/em-wall-xray-access.log",
			"error":    opt.LogDir + "/em-wall-xray-error.log",
		}
	}
	out.Routing.DomainStrategy = "AsIs"

	// Explicit connection policy. xray's defaults close a connection after
	// 300s without traffic, which silently cuts long-lived but quiet
	// streams — SSH sessions, IMAP IDLE (29 min), push and chat sockets,
	// idle WebSockets. connIdle is raised past those; the half-close
	// timers keep xray's defaults so finished transfers are still reaped
	// promptly.
	// Metrics endpoint (loopback only) for per-node observatory health.
	out.Metrics = json.RawMessage(`{"tag":"` + MetricsTag + `","listen":"127.0.0.1:` + strconv.Itoa(MetricsPort) + `"}`)

	// Per-outbound byte counters (read from the metrics endpoint's stats)
	// tell the daemon which pool node actually moved traffic and whether
	// anything came back — what a passing health ping can't.
	out.Policy = json.RawMessage(`{"levels":{"0":{"handshake":8,"connIdle":1800,"uplinkOnly":2,"downlinkOnly":5}},"system":{"statsOutboundUplink":true,"statsOutboundDownlink":true}}`)

	// Blackhole FIRST. xray sends anything no routing rule matches to its
	// first outbound; every inbound here has an explicit rule, so nothing
	// should ever reach it — but if something does, it must fail closed,
	// and the first outbound must not move when an entry is added or
	// renamed, or live config updates couldn't reproduce it.
	out.Outbounds = append(out.Outbounds, json.RawMessage(`{"tag":"`+TagBlock+`","protocol":"blackhole"}`))

	// gRPC API: a dokodemo inbound + the service list the supervisor's
	// live add/remove and balancer-info calls need. The api routing rule is
	// added first so api traffic can't be swallowed by a user catch-all
	// rule. Always on: the supervisor applies config changes to the running
	// process through this API (inbounds, outbounds, the whole routing
	// section) instead of restarting it, and a restart drops every live
	// connection through every entry. With the API gated on dialer slots,
	// a config without masters could only ever be changed by restart.
	{
		out.API = json.RawMessage(`{"tag":"` + ApiTag + `","services":["HandlerService","RoutingService","ObservatoryService","StatsService"]}`)
		out.Stats = json.RawMessage(`{}`)
		out.Inbounds = append(out.Inbounds, inbound{
			Tag:      ApiTag,
			Listen:   "127.0.0.1",
			Port:     ApiPort,
			Protocol: "dokodemo-door",
			Settings: map[string]any{"address": "127.0.0.1"},
		})
		apiRule, _ := json.Marshal(map[string]any{
			"type":        "field",
			"inboundTag":  []string{ApiTag},
			"outboundTag": ApiTag,
		})
		out.Routing.Rules = append(out.Routing.Rules, apiRule)
	}

	// User rules first — they take precedence over per-entry pairs.
	if r := strings.TrimSpace(opt.RoutingRules); r != "" && r != "[]" {
		var userRules []json.RawMessage
		if err := json.Unmarshal([]byte(r), &userRules); err != nil {
			return nil, fmt.Errorf("xray: user routing rules: %w", err)
		}
		out.Routing.Rules = append(out.Routing.Rules, userRules...)
	}

	for _, e := range sorted {
		out.Inbounds = append(out.Inbounds, inbound{
			Tag:      InboundTag(e.Name),
			Listen:   "127.0.0.1",
			Port:     e.SocksPort,
			Protocol: "socks",
			Settings: map[string]any{
				"auth": "noauth",
				"udp":  true,
				"ip":   "127.0.0.1",
			},
		})

		var ob map[string]any
		if err := json.Unmarshal([]byte(e.Outbound), &ob); err != nil {
			return nil, fmt.Errorf("xray: entry %q: outbound JSON: %w", e.Name, err)
		}
		ob["tag"] = OutboundTag(e.Name)
		if e.Mux {
			applyMux(ob)
		}
		// Master entry: tunnel its own transport through the dialer chain.
		if _, ok := masters[normalizeName(e.Name)]; ok {
			raw, err := json.Marshal(ob)
			if err != nil {
				return nil, fmt.Errorf("xray: entry %q: re-marshal outbound: %w", e.Name, err)
			}
			masterObs[normalizeName(e.Name)] = raw
			injectDialerProxy(ob, DialerOutboundTag(e.Name))
		} else if f, ok := frags[normalizeName(e.Name)]; ok && applyFragment(ob, f) {
			usedFrags[FragmentOutboundTag(f)] = f
		}
		// Auto-heal a known-bad shape we used to ship: xhttp's "extra"
		// must be a JSON object (xray's conf.SplitHTTPConfig), but an
		// earlier link-import build stored it as a string. Decode it
		// back to an object here so legacy entries don't fail xray's
		// startup; if the string isn't valid JSON, drop the field so
		// xray at least starts (without that optional config).
		healXHTTPExtra(ob)
		rawOut, err := json.Marshal(ob)
		if err != nil {
			return nil, fmt.Errorf("xray: entry %q: re-marshal outbound: %w", e.Name, err)
		}
		out.Outbounds = append(out.Outbounds, rawOut)

		pair, _ := json.Marshal(map[string]any{
			"type":        "field",
			"inboundTag":  []string{InboundTag(e.Name)},
			"outboundTag": OutboundTag(e.Name),
		})
		out.Routing.Rules = append(out.Routing.Rules, pair)
	}

	// Per-master dialer slots: inbound + dialer socks outbound + member
	// outbounds (prefix-tagged) + balancer + inbound→balancer rule. Sorted
	// by slot index for deterministic output.
	slots := append([]DialerSlot(nil), opt.DialerSlots...)
	sort.Slice(slots, func(i, j int) bool { return slots[i].Index < slots[j].Index })
	for _, slot := range slots {
		out.Inbounds = append(out.Inbounds, inbound{
			Tag:      SlotInboundTag(slot.Index),
			Listen:   "127.0.0.1",
			Port:     SlotPort(slot.Index),
			Protocol: "socks",
			Settings: map[string]any{"auth": "noauth", "udp": true, "ip": "127.0.0.1"},
		})

		// One dialer outbound per master (owner + aliases), all into the
		// same slot inbound: each master's sockopt keeps pointing at its
		// own stable tag, so aliasing never changes an entry's outbound.
		for _, m := range slot.SlotMasters() {
			dialerOut, _ := json.Marshal(map[string]any{
				"tag":      DialerOutboundTag(m),
				"protocol": "socks",
				"settings": map[string]any{
					"servers": []any{map[string]any{"address": "127.0.0.1", "port": SlotPort(slot.Index)}},
				},
			})
			out.Outbounds = append(out.Outbounds, dialerOut)
		}

		// SlotMasters lists the owner first; the owner's setting wins, then
		// the first alias that has one.
		slotFrag, fragged := Fragment{}, false
		for _, m := range slot.SlotMasters() {
			if f, ok := frags[normalizeName(m)]; ok {
				slotFrag, fragged = f, true
				break
			}
		}

		for _, m := range slot.Members {
			var mob map[string]any
			if err := json.Unmarshal(m.Outbound, &mob); err != nil {
				return nil, fmt.Errorf("xray: slot %d member %q: outbound JSON: %w", slot.Index, m.Key, err)
			}
			mob["tag"] = SlotMemberTag(slot.Index, m.Key)
			if fragged && applyFragment(mob, slotFrag) {
				usedFrags[FragmentOutboundTag(slotFrag)] = slotFrag
			}
			healXHTTPExtra(mob)
			raw, err := json.Marshal(mob)
			if err != nil {
				return nil, fmt.Errorf("xray: slot %d member %q: re-marshal: %w", slot.Index, m.Key, err)
			}
			out.Outbounds = append(out.Outbounds, raw)
		}

		// leastLoad reads the burst observatory's live health-ping window
		// and spreads connections over the best `expected` healthy members;
		// a node whose recent pings fail sinks immediately, so the balancer
		// switches off a degraded node within a ping or two. Two, not one:
		// with a single winner every connection of every master sharing the
		// slot rides one node, and that node dying drops all of them at
		// once. Spreading costs nothing in exit stability — a master's exit
		// IP is its own server whichever node carries the tunnel. No maxRTT
		// cap is set on purpose: if EVERY node is slow (local network down)
		// we still want the least-bad ones rather than a total blackout.
		//
		// fallbackTag covers the moments leastLoad has nothing to rank:
		// right after xray starts (no ping has completed yet — measured:
		// every master connection failed for the first ~interval) and when
		// every member's last pings failed. Either way a member that might
		// work beats a guaranteed failure.
		//
		// leastLoad sorts by RTT deviation first and average RTT only second,
		// so on its own "best two" means "the two steadiest", and a steady
		// 700ms node beats a 120ms one with 20ms of jitter. When the daemon
		// has a shortlist (Preferred, ranked on average + jitter + failures),
		// costs push everything else behind it; see slotDemotedCost.
		expected := slotBalancerExpected
		if slot.Expected > 0 {
			expected = slot.Expected
		}
		settings := map[string]any{
			"expected":  expected,
			"tolerance": SlotBalancerTolerance,
		}
		// Broken members (the path prober's verdict) sort behind everything,
		// even demoted members, and never serve as the fallback — unless
		// every member is broken, when the ranking is all there is.
		broken := slot.brokenSet()
		usable := func(k string) bool { return !broken[k] }
		if len(broken) >= len(slot.Members) {
			broken, usable = nil, func(string) bool { return true }
		}
		// Proven members (seen carrying every master on the slot) go ahead
		// of the rest: a ping doesn't show whether a node reaches the
		// master's server. The spread is capped at their count, or
		// expected=2 with one proven member would hand every other
		// connection to an unproven one; xray still steps outside the tier
		// when the proven members stop answering.
		proven := slot.provenSet(broken)
		carrier := usable
		if proven != nil {
			carrier = func(k string) bool { return proven[k] }
			expected = min(expected, len(proven))
			settings["expected"] = expected
		}
		fallback := ""
		for _, m := range slot.Members {
			if carrier(m.Key) {
				fallback = m.Key
				break
			}
		}
		var costs []any
		exact := func(k string, v float64) {
			costs = append(costs, map[string]any{
				"regexp": true,
				"match":  "^" + regexp.QuoteMeta(SlotMemberTag(slot.Index, k)) + "$",
				"value":  v,
			})
		}
		// First match wins: broken before preferred, so a broken member the
		// shortlist hasn't caught up with yet still sorts last.
		for _, m := range slot.Members {
			if broken[m.Key] {
				exact(m.Key, slotBrokenCost)
			}
		}
		// Unproven before preferred too: a shortlist that hasn't caught up
		// with the prober yet must not keep an unproven member ahead.
		if proven != nil {
			for _, m := range slot.Members {
				if !broken[m.Key] && !proven[m.Key] {
					exact(m.Key, slotUnprovenCost)
				}
			}
		}
		if pref := slot.presentPreferred(); len(pref) > 0 {
			for _, k := range pref {
				exact(k, 1)
			}
			// Catches every member not listed above.
			costs = append(costs, map[string]any{
				"regexp": false,
				"match":  SlotOutboundPrefix(slot.Index),
				"value":  slotDemotedCost,
			})
			for _, k := range pref {
				if carrier(k) {
					fallback = k
					break
				}
			}
		}
		if len(costs) > 0 {
			settings["costs"] = costs
		}
		if slot.Fallback != "" && carrier(slot.Fallback) {
			for _, m := range slot.Members {
				if m.Key == slot.Fallback {
					fallback = m.Key
				}
			}
		}
		balancer := map[string]any{
			"tag":      SlotBalancerTag(slot.Index),
			"selector": []string{SlotOutboundPrefix(slot.Index)},
			"strategy": map[string]any{
				"type":     "leastLoad",
				"settings": settings,
			},
		}
		if fallback != "" {
			balancer["fallbackTag"] = SlotMemberTag(slot.Index, fallback)
		}
		bal, _ := json.Marshal(balancer)
		out.Routing.Balancers = append(out.Routing.Balancers, bal)

		rule, _ := json.Marshal(map[string]any{
			"type":        "field",
			"inboundTag":  []string{SlotInboundTag(slot.Index)},
			"balancerTag": SlotBalancerTag(slot.Index),
		})
		out.Routing.Rules = append(out.Routing.Rules, rule)
	}

	// One shared burst observatory feeds every slot's leastLoad strategy.
	// Its prefix selector matches all slot member outbounds. Unlike the
	// classic observatory (periodic averaged probe), burst keeps a rolling
	// health-ping window per node, so leastLoad reacts to a failing node on
	// the next ping instead of waiting out a 60s average.
	//
	// Emitted even with no slots: it idles with nothing matching its
	// selector, and having it present from the start means the first
	// master a user adds applies live instead of restarting xray (the
	// observatory is not something the API can add).
	{
		probeURL := strings.TrimSpace(opt.ObservatoryProbeURL)
		if probeURL == "" {
			probeURL = DefaultProbeURL
		}
		interval := strings.TrimSpace(opt.ObservatoryInterval)
		if interval == "" {
			interval = DefaultProbeInterval
		}
		sampling := opt.ObservatorySampling
		if sampling <= 0 {
			sampling = DefaultProbeSampling
		}
		timeout := strings.TrimSpace(opt.ObservatoryTimeout)
		if timeout == "" {
			timeout = DefaultProbeTimeout
		}
		out.BurstObservatory, _ = json.Marshal(map[string]any{
			"subjectSelector": []string{ObservatorySelectorPrefix},
			"pingConfig": map[string]any{
				"destination": probeURL,
				"interval":    interval,
				"sampling":    sampling,
				"timeout":     timeout,
			},
		})
	}

	// Path prober: one password-auth socks inbound whose username picks the
	// outbound — a slot member, or a master chained through one member. Its
	// rules go right after the api rule, ahead of user rules: they only
	// match the probe inbound, and a user catch-all must not swallow them.
	// Subscription exit probes (ExitProbes) ride the same inbound.
	if len(slots) > 0 || len(opt.ExitProbes) > 0 {
		var accounts []any
		var probeRules []json.RawMessage
		route := func(tag string) {
			accounts = append(accounts, map[string]any{"user": tag, "pass": ProbePassword})
			r, _ := json.Marshal(map[string]any{
				"type":        "field",
				"inboundTag":  []string{ProbeTag},
				"user":        []string{tag},
				"outboundTag": tag,
			})
			probeRules = append(probeRules, r)
		}
		for _, slot := range slots {
			for _, m := range slot.Members {
				route(SlotMemberTag(slot.Index, m.Key))
			}
			for _, master := range slot.SlotMasters() {
				raw, ok := masterObs[normalizeName(master)]
				if !ok {
					continue
				}
				for _, m := range slot.Members {
					var cob map[string]any
					if err := json.Unmarshal(raw, &cob); err != nil {
						return nil, fmt.Errorf("xray: chain probe %q: %w", master, err)
					}
					tag := ChainProbeTag(slot.Index, master, m.Key)
					cob["tag"] = tag
					injectDialerProxy(cob, SlotMemberTag(slot.Index, m.Key))
					healXHTTPExtra(cob)
					b, err := json.Marshal(cob)
					if err != nil {
						return nil, fmt.Errorf("xray: chain probe %q: %w", master, err)
					}
					out.Outbounds = append(out.Outbounds, b)
					route(tag)
				}
			}
		}
		for _, p := range opt.ExitProbes {
			var ob map[string]any
			if err := json.Unmarshal(p.Outbound, &ob); err != nil {
				// One unparseable node must not take xray down; the prober
				// just never measures it.
				continue
			}
			tag := ExitProbeTag(p.SubID, p.Key)
			ob["tag"] = tag
			healXHTTPExtra(ob)
			b, err := json.Marshal(ob)
			if err != nil {
				continue
			}
			out.Outbounds = append(out.Outbounds, b)
			route(tag)
		}
		out.Inbounds = append(out.Inbounds, inbound{
			Tag:      ProbeTag,
			Listen:   "127.0.0.1",
			Port:     ProbePort,
			Protocol: "socks",
			Settings: map[string]any{"auth": "password", "accounts": accounts, "udp": false},
		})
		// Anything else on the probe inbound fails closed.
		catch, _ := json.Marshal(map[string]any{
			"type":        "field",
			"inboundTag":  []string{ProbeTag},
			"outboundTag": TagBlock,
		})
		probeRules = append(probeRules, catch)
		rest := append([]json.RawMessage(nil), out.Routing.Rules[1:]...)
		out.Routing.Rules = append(append(out.Routing.Rules[:1], probeRules...), rest...)
	}

	fragTags := make([]string, 0, len(usedFrags))
	for t := range usedFrags {
		fragTags = append(fragTags, t)
	}
	sort.Strings(fragTags)
	for _, t := range fragTags {
		out.Outbounds = append(out.Outbounds, fragmentOutbound(usedFrags[t]))
	}

	// Always-present outbounds so user rules can reference them (TagBlock
	// was emitted first, above).
	out.Outbounds = append(out.Outbounds,
		json.RawMessage(`{"tag":"`+TagDirect+`","protocol":"freedom"}`),
	)

	return json.MarshalIndent(out, "", "  ")
}

// injectDialerProxy sets streamSettings.sockopt.dialerProxy on an outbound
// map, creating the nested objects as needed. This is what makes a master
// entry dial its own server through the balancer slot.
func injectDialerProxy(ob map[string]any, dialerTag string) {
	ss, _ := ob["streamSettings"].(map[string]any)
	if ss == nil {
		ss = map[string]any{}
		ob["streamSettings"] = ss
	}
	sock, _ := ss["sockopt"].(map[string]any)
	if sock == nil {
		sock = map[string]any{}
		ss["sockopt"] = sock
	}
	sock["dialerProxy"] = dialerTag
}

// healXHTTPExtra mutates ob in place if it carries a stream-settings
// path of (.streamSettings.xhttpSettings.extra) whose value is a
// string. Older em-wall link-import builds stored that field as a
// raw string when the share link's "extra" param was a URL-encoded
// JSON blob; xray-core deserializes it as conf.SplitHTTPConfig and
// rejects a string with:
//
//	Failed to build XHTTP config. > Failed to unmarshal "extra".
//	> json: cannot unmarshal string into Go value of type conf.SplitHTTPConfig
//
// If the string parses as a JSON object we promote it to the object
// form; if it doesn't, we drop the field so xray at least starts.
func healXHTTPExtra(ob map[string]any) {
	ss, ok := ob["streamSettings"].(map[string]any)
	if !ok {
		return
	}
	xh, ok := ss["xhttpSettings"].(map[string]any)
	if !ok {
		return
	}
	switch e := xh["extra"].(type) {
	case string:
		if e == "" {
			delete(xh, "extra")
			return
		}
		var decoded map[string]any
		if json.Unmarshal([]byte(e), &decoded) == nil {
			xh["extra"] = decoded
		} else {
			delete(xh, "extra")
		}
	}
}

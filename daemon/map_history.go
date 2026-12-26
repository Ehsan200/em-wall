package main

import (
	"context"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ehsan/em-wall/core/geo"
	"github.com/ehsan/em-wall/core/ipc"
)

// The map's last 30 minutes.
//
// The live map only knows what is open right now; "why was that slow ten
// minutes ago, and where did it go then?" needs a recording. Every
// mapHistoryInterval the recorder takes the bytes each rule moved through
// each upstream since the last tick, and which pool node was carrying it.
// Counters are read, never reset, and connections that closed in between
// leave their remainder behind (liveConns.gone), so short ones count too.
//
// It runs whether or not the map is open, so a tick must stay cheap: it
// stores rule IDs, upstream names and hostnames as they are. Which group a
// rule belongs to and where a server is are worked out when the map asks.
//
// In memory only: a daemon restart starts a fresh history. Direct traffic
// isn't recorded — it would mean reading the system connection table all
// day.

const (
	mapHistoryInterval = 10 * time.Second
	mapHistorySpan     = 30 * time.Minute
	mapHistoryCap      = int(mapHistorySpan / mapHistoryInterval)
	mapHistoryKeysCap  = 128  // (rule, upstream, node) triples per sample, busiest first
	mapHistoryHostsCap = 16   // destinations remembered per triple
	mapEventsCap       = 200  // events held
	mapGoneCap         = 4096 // closed connections' remainders between two ticks
	// mapEventBlip: an outage over before this long is not worth a mark.
	mapEventBlip = 15 * time.Second
)

// flowBytes counts bytes both ways.
type flowBytes struct{ up, down int64 }

// goneKey is what is kept of a closed connection until the next tick.
type goneKey struct {
	name string
	flow connFlow // Sent zeroed
}

// noteGoneLocked keeps what t moved since the last sample.
func (l *liveConns) noteGoneLocked(t *flowMeter) {
	if !l.recording {
		return
	}
	b := flowBytes{t.up.Load() - t.seen.up, t.down.Load() - t.seen.down}
	if b.up <= 0 && b.down <= 0 {
		return
	}
	k := goneKey{t.name, t.flow}
	k.flow.Sent = 0
	g, ok := l.gone[k]
	if !ok && len(l.gone) >= mapGoneCap {
		return
	}
	if l.gone == nil {
		l.gone = map[goneKey]flowBytes{}
	}
	l.gone[k] = flowBytes{g.up + b.up, g.down + b.down}
}

// histDelta is what one connection (or several closed ones to the same
// place) moved since the last tick.
type histDelta struct {
	name  string
	flow  connFlow
	bytes flowBytes
	open  bool
}

// deltas returns the bytes moved since the previous call. The first call
// only takes the baseline: what older connections moved before it isn't
// this interval's.
func (l *liveConns) deltas() []histDelta {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	first := !l.recording
	l.recording = true
	out := make([]histDelta, 0, len(l.conns)+len(l.udp)+len(l.gone))
	l.eachLocked(func(t *flowMeter) {
		cur := flowBytes{t.up.Load(), t.down.Load()}
		d := histDelta{name: t.name, flow: t.flow, open: true}
		if !first {
			d.bytes = flowBytes{cur.up - t.seen.up, cur.down - t.seen.down}
		}
		t.seen = cur
		out = append(out, d)
	})
	for k, b := range l.gone {
		out = append(out, histDelta{name: k.name, flow: k.flow, bytes: b})
	}
	l.gone = nil
	return out
}

// histKey is one recorded line: a rule, the upstream and the pool node, a
// call's media apart from the rest.
type histKey struct {
	rule int64
	name string
	node string // pool member key, "" = no pool
	call string // connFlow.Call
}

type histCell struct {
	up, down float64 // bytes/s
	conns    int
	quic     int    // of conns
	host     string // busiest destination this interval
	ip       netip.Addr
	bytes    int64
}

type histSample struct {
	at    time.Time
	cells map[histKey]histCell
	down  []string // upstreams out at the time that had carried traffic
}

type mapHistory struct {
	d   *handlerDeps
	now func() time.Time
	// nodeOf names the pool node carrying an upstream; tests replace it.
	nodeOf func(name string) mapPoolNode
	// standing is upstreamStanding; tests replace it.
	standing func() map[string]ipc.MapHopDTO

	mu      sync.Mutex
	last    time.Time
	samples []histSample
	events  []ipc.MapEventDTO
	carried map[string]time.Time   // upstream → last sample it moved bytes in
	nodes   map[string]mapPoolNode // pool nodes seen, for their hosts
	ids     map[string]int64       // path → ID
	nextID  int64
}

func newMapHistory(d *handlerDeps) *mapHistory {
	h := &mapHistory{d: d, now: time.Now, standing: d.upstreamStanding,
		carried: map[string]time.Time{}, nodes: map[string]mapPoolNode{}, ids: map[string]int64{}}
	h.nodeOf = h.currentNode
	return h
}

func (h *mapHistory) run(ctx context.Context) {
	if h == nil || h.d.xraySup == nil {
		return
	}
	h.tick(h.d.xraySup.live.deltas())
	t := time.NewTicker(mapHistoryInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			h.tick(h.d.xraySup.live.deltas())
		}
	}
}

// currentNode is the pool node most of name's recent connections went to,
// from the loaded slots alone (no store read).
func (h *mapHistory) currentNode(name string) mapPoolNode {
	sup := h.d.xraySup
	if sup == nil {
		return mapPoolNode{}
	}
	sup.mu.Lock()
	slots := sup.loadedSlots
	sup.mu.Unlock()
	nodes := slotCarriers(displayUpstream(name), slots, activeXrayAccess.Load(), sup.timeline, func(string) string { return "" })
	if len(nodes) == 0 {
		return mapPoolNode{}
	}
	return nodes[0]
}

func (h *mapHistory) tick(ds []histDelta) {
	now := h.now()
	cells := map[histKey]histCell{}
	nodes := map[string]mapPoolNode{}
	h.mu.Lock()
	secs := now.Sub(h.last).Seconds()
	if h.last.IsZero() || secs <= 0 || secs > 6*mapHistoryInterval.Seconds() {
		secs = mapHistoryInterval.Seconds() // first tick, or the machine slept
	}
	h.last = now
	h.mu.Unlock()

	for _, d := range ds {
		if isDirectUpstream(d.name) {
			continue
		}
		n, ok := nodes[d.name]
		if !ok {
			n = h.nodeOf(d.name)
			nodes[d.name] = n
		}
		k := histKey{d.flow.RuleID, d.name, n.key, d.flow.Call}
		c := cells[k]
		c.up += float64(d.bytes.up) / secs
		c.down += float64(d.bytes.down) / secs
		if d.open {
			c.conns++
			if d.flow.quic() {
				c.quic++
			}
		}
		if b := d.bytes.up + d.bytes.down; b > c.bytes || c.host == "" {
			c.host, c.ip, c.bytes = d.flow.Host, d.flow.DestIP, b
		}
		cells[k] = c
	}
	trimCells(cells, mapHistoryKeysCap)

	standing := h.standing()
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, c := range cells {
		if c.up+c.down > 0 {
			h.carried[k.name] = now
		}
	}
	for _, n := range nodes {
		if n.key != "" {
			h.nodes[n.key] = n
		}
	}
	s := histSample{at: now, cells: cells, down: h.downLocked(now, standing)}
	h.samples = append(h.samples, s)
	h.pruneLocked(now)
}

func (h *mapHistory) pruneLocked(now time.Time) {
	i := max(0, len(h.samples)-mapHistoryCap)
	for i < len(h.samples) && now.Sub(h.samples[i].at) > mapHistorySpan {
		i++
	}
	h.samples = append([]histSample(nil), h.samples[i:]...)
	oldest := now.Add(-mapHistorySpan).Unix()
	j := max(0, len(h.events)-mapEventsCap)
	for j < len(h.events) && h.events[j].At < oldest {
		j++
	}
	h.events = append([]ipc.MapEventDTO(nil), h.events[j:]...)
	for n, at := range h.carried {
		if now.Sub(at) > mapHistorySpan {
			delete(h.carried, n)
		}
	}
	if len(h.nodes) > 512 { // subscriptions re-key their nodes; keep the used ones
		used := map[string]bool{}
		for _, s := range h.samples {
			for k := range s.cells {
				used[k.node] = true
			}
		}
		for k := range h.nodes {
			if !used[k] {
				delete(h.nodes, k)
			}
		}
	}
	if len(h.ids) > 4096 {
		h.ids = map[string]int64{} // new IDs; clients refetch everything each minute
	}
}

// trimCells keeps the n busiest cells.
func trimCells(cells map[histKey]histCell, n int) {
	if len(cells) <= n {
		return
	}
	ks := make([]histKey, 0, len(cells))
	for k := range cells {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool {
		a, b := cells[ks[i]], cells[ks[j]]
		return a.up+a.down > b.up+b.down
	})
	for _, k := range ks[n:] {
		delete(cells, k)
	}
}

// downLocked lists the upstreams that don't answer now and carried traffic
// within the span. One that never carries anything isn't news.
func (h *mapHistory) downLocked(now time.Time, standing map[string]ipc.MapHopDTO) []string {
	var out []string
	for n, s := range standing {
		if s.State != ipc.MapHopDown {
			continue
		}
		if at, ok := h.carried[n]; ok && now.Sub(at) <= mapHistorySpan {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// downNow is downLocked for the live map.
func (h *mapHistory) downNow() []string {
	if h == nil {
		return nil
	}
	standing := h.standing()
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.downLocked(h.now(), standing)
}

// event marks something on the timeline. Nil-safe.
func (h *mapHistory) event(kind, name string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.eventLocked(kind, name)
}

func (h *mapHistory) eventLocked(kind, name string) {
	h.events = append(h.events, ipc.MapEventDTO{At: h.now().Unix(), Kind: kind, Name: name})
}

// upstreamEdge marks an upstream going out, being demoted or coming back,
// if it carried traffic lately. kind is ipc.MapEventDown, Flaky or Up.
func (h *mapHistory) upstreamEdge(kind, name string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if at, ok := h.carried[name]; !ok || h.now().Sub(at) > mapHistorySpan {
		return
	}
	label := displayUpstream(name)
	if kind == ipc.MapEventUp {
		// Only news after a mark that it was out; a blip takes both away.
		for i := len(h.events) - 1; i >= 0; i-- {
			e := h.events[i]
			if e.Name != label || (e.Kind != ipc.MapEventDown && e.Kind != ipc.MapEventFlaky && e.Kind != ipc.MapEventUp) {
				continue
			}
			if e.Kind == ipc.MapEventUp {
				return
			}
			if e.Kind == ipc.MapEventDown && h.now().Unix()-e.At < int64(mapEventBlip/time.Second) {
				h.events = append(h.events[:i], h.events[i+1:]...)
				return
			}
			h.eventLocked(kind, label)
			return
		}
		return
	}
	h.eventLocked(kind, label)
}

// history answers map.history. A path is a group (or, without one, a
// rule), a binding, an upstream and a pool node; its destination is where
// it moved the most bytes over the whole span, so a path doesn't jump
// between cities from sample to sample.
func (m *mapService) history(ctx context.Context, p ipc.MapHistoryParams) ipc.MapHistoryResult {
	res := ipc.MapHistoryResult{Paths: []ipc.MapHistoryPath{}, Samples: []ipc.MapHistorySample{}, Events: []ipc.MapEventDTO{}}
	h := m.d.mapHist
	if h == nil {
		return res
	}
	env := m.env(ctx, m.now())
	return h.render(res, p.Since, env, m.locator(), func(key string) string { return nodeLabel(env.names, key) })
}

// histPath collects one path while rendering.
type histPath struct {
	id    int64
	key   histKey // any of the cells behind it
	rule  mapRule
	hosts map[string]int64 // host → bytes
	ips   map[string]netip.Addr
	sent  bool
}

func (h *mapHistory) render(res ipc.MapHistoryResult, since int64, env mapEnv, loc geo.Locator, label func(string) string) ipc.MapHistoryResult {
	h.mu.Lock()
	samples := h.samples // replaced, never changed in place
	for _, e := range h.events {
		if e.At > since {
			res.Events = append(res.Events, e)
		}
	}
	nodes := make(map[string]mapPoolNode, len(h.nodes))
	for k, n := range h.nodes {
		nodes[k] = n
	}
	paths := map[string]*histPath{}
	pathOf := func(k histKey) *histPath {
		r, _ := env.rule(k.rule)
		id := r.group.key
		if id == "" {
			id = "#" + strconv.FormatInt(k.rule, 10)
		}
		key := strings.Join([]string{id, r.iface, k.name, k.node, k.call}, "\x00")
		p := paths[key]
		if p == nil {
			if h.ids[key] == 0 {
				h.nextID++
				h.ids[key] = h.nextID
			}
			p = &histPath{id: h.ids[key], key: k, rule: r, hosts: map[string]int64{}, ips: map[string]netip.Addr{}}
			paths[key] = p
		}
		return p
	}
	down := map[string]ipc.MapHopDTO{}
	for _, s := range samples {
		flows := map[int64]*ipc.MapHistoryFlow{}
		out := ipc.MapHistorySample{At: s.at.Unix(), Flows: []ipc.MapHistoryFlow{}}
		wanted := out.At > since
		for k, c := range s.cells {
			p := pathOf(k)
			if host := c.host; host != "" || c.ip.IsValid() {
				if host == "" {
					host = c.ip.String()
				}
				if _, ok := p.hosts[host]; ok || len(p.hosts) < mapHistoryHostsCap {
					p.hosts[host] += c.bytes + 1
					p.ips[host] = c.ip
				}
			}
			if !wanted {
				continue
			}
			p.sent = true
			f := flows[p.id]
			if f == nil {
				f = &ipc.MapHistoryFlow{ID: p.id}
				flows[p.id] = f
			}
			f.Up, f.Down, f.Conns, f.Quic = f.Up+c.up, f.Down+c.down, f.Conns+c.conns, f.Quic+c.quic
		}
		if !wanted {
			continue
		}
		for _, f := range flows {
			out.Flows = append(out.Flows, *f)
		}
		sort.Slice(out.Flows, func(i, j int) bool { return out.Flows[i].ID < out.Flows[j].ID })
		for _, n := range s.down {
			d, ok := down[n]
			if !ok {
				d = serverHop(n, env, loc)
				d.State, d.Ms = ipc.MapHopDown, 0
				down[n] = d
			}
			out.Down = append(out.Down, d)
		}
		res.Samples = append(res.Samples, out)
	}
	h.mu.Unlock()

	for _, p := range paths {
		if !p.sent {
			continue
		}
		var carriers []mapPoolNode
		if p.key.node != "" {
			n := nodes[p.key.node]
			n.key, n.label = p.key.node, label(p.key.node)
			n.share, n.picks, n.state, n.ms = 1, accessDominanceMin, "", 0 // the node of that moment, not a guess
			carriers = []mapPoolNode{n}
		}
		g := drawnGroup(p.rule.group, p.key.call)
		f := ipc.MapFlowDTO{Group: g.key, GroupName: g.name, GroupColor: g.color, Call: p.key.call,
			Iface: p.rule.iface, Upstream: env.upstream(p.key.name).display,
			Hosts: topHosts(p.hosts, mapHostsCap)}
		hops := upstreamHops(p.key.name, carriers, env, loc)
		for i := range hops {
			hops[i].State, hops[i].Ms = "", 0 // today's health says nothing about then
		}
		dest := ipc.MapHopDTO{Role: ipc.MapHopDest}
		if len(f.Hosts) > 0 {
			dest.Label, dest.Host = f.Hosts[0], f.Hosts[0]
			if a, ok := destAddr(p.key.name, connFlow{Host: f.Hosts[0], DestIP: p.ips[f.Hosts[0]]}, env); ok {
				placeHop(&dest, a, loc)
			}
		}
		f.Hops = append(hops, dest)
		res.Paths = append(res.Paths, ipc.MapHistoryPath{ID: p.id, Flow: f})
	}
	sort.Slice(res.Paths, func(i, j int) bool { return res.Paths[i].ID < res.Paths[j].ID })
	return res
}

// serverHop is upstream name's server as the map draws it: placed at its
// measured exit when that is a different machine.
func serverHop(name string, env mapEnv, loc geo.Locator) ipc.MapHopDTO {
	hops := upstreamHops(name, nil, env, loc)
	s := hops[1]
	if len(hops) > 2 && hops[2].Precision != "" {
		e := hops[2]
		s.Country, s.CountryName, s.City = e.Country, e.CountryName, e.City
		s.Lat, s.Lon, s.Precision = e.Lat, e.Lon, e.Precision
		s.ASN, s.Org, s.Anycast = e.ASN, e.Org, e.Anycast
	}
	return s
}

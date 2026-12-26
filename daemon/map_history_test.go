package main

import (
	"encoding/json"
	"io"
	"net/netip"
	"testing"
	"time"

	"github.com/ehsan/em-wall/core/ipc"
)

type histRig struct {
	h        *mapHistory
	env      *fakeMapEnv
	now      time.Time
	standing map[string]ipc.MapHopDTO
	node     mapPoolNode
}

func newHistRig() *histRig {
	r := &histRig{env: mapFixture(), now: time.Unix(100000, 0), standing: map[string]ipc.MapHopDTO{}}
	r.h = newMapHistory(&handlerDeps{})
	r.h.now = func() time.Time { return r.now }
	r.h.standing = func() map[string]ipc.MapHopDTO { return r.standing }
	r.h.nodeOf = func(name string) mapPoolNode {
		if name == "_xray_m" {
			return r.node
		}
		return mapPoolNode{}
	}
	return r
}

func (r *histRig) tick(ds ...histDelta) {
	r.now = r.now.Add(mapHistoryInterval)
	r.h.tick(ds)
}

func (r *histRig) render(since int64) ipc.MapHistoryResult {
	return r.h.render(ipc.MapHistoryResult{}, since, r.env, testLocator(), func(k string) string { return "node " + k })
}

func moved(name, host string, rule int64, up, down int64) histDelta {
	return histDelta{name: name, flow: connFlow{Host: host, DestIP: ipFake, RuleID: rule}, bytes: flowBytes{up, down}, open: true}
}

// Rules of one group on one path are one line; a pool node change is a new
// one, drawn through the node that carried it then.
func TestMapHistoryPaths(t *testing.T) {
	r := newHistRig()
	r.env.rules[3] = r.env.rules[1] // a second Spotify rule
	r.node = mapPoolNode{key: "n1", host: "node1.example"}
	r.tick(moved("_xray_m", "a.spotify.com", 1, 100, 1000), moved("_xray_m", "b.spotify.com", 3, 0, 9000),
		moved("_xray_solo", ipNyc.String(), 2, 0, 500), moved(directUpstream, "challenges.cloudflare.com", 1, 9, 9))
	r.node = mapPoolNode{key: "n2"}
	r.tick(moved("_xray_m", "a.spotify.com", 1, 0, 2000))

	got := r.render(0)
	if len(got.Samples) != 2 || len(got.Paths) != 3 {
		t.Fatalf("%d samples, %d paths, want 2 and 3: %+v", len(got.Samples), len(got.Paths), got.Paths)
	}
	byID := map[int64]ipc.MapFlowDTO{}
	var viaN1 int64
	for _, p := range got.Paths {
		byID[p.ID] = p.Flow
		if p.Flow.Upstream == "m" && p.Flow.Hops[1].Label == "node n1" {
			viaN1 = p.ID
		}
	}
	first := got.Samples[0].Flows
	if len(first) != 2 {
		t.Fatalf("first sample = %+v, want Spotify and solo (never the direct upstream)", first)
	}
	for _, f := range first {
		if f.ID == viaN1 && (f.Down != 1000 || f.Up != 10 || f.Conns != 2) {
			t.Errorf("spotify = %+v, want 1000 B/s down, 10 up, 2 conns", f)
		}
	}
	s := byID[viaN1]
	if s.Group != "spotify" || s.Hosts[0] != "b.spotify.com" || s.Hops[1].City != "Istanbul" || s.Hops[1].Uncertain ||
		s.Hops[len(s.Hops)-1].City != "Amsterdam" {
		t.Errorf("spotify path = %+v", s)
	}
	second := got.Samples[1].Flows
	if len(second) != 1 || second[0].ID == viaN1 {
		t.Errorf("second sample = %+v, want one flow on another path", second)
	}

	// Later calls only get what is new, under the same IDs.
	since := got.Samples[0].At
	more := r.render(since)
	if len(more.Samples) != 1 || len(more.Paths) != 1 || more.Paths[0].ID != second[0].ID {
		t.Errorf("since: %+v", more)
	}
	if b, err := json.Marshal(r.render(1 << 40)); err != nil || len(b) == 0 {
		t.Errorf("empty answer: %s %v", b, err)
	}
}

func TestMapHistorySpan(t *testing.T) {
	r := newHistRig()
	r.h.event(ipc.MapEventNetwork, "")
	for i := 0; i < mapHistoryCap+20; i++ {
		r.tick(moved("_xray_solo", "x", 2, 1, 1))
	}
	got := r.render(0)
	if len(got.Samples) > mapHistoryCap || len(got.Events) != 0 {
		t.Errorf("%d samples, %d events: want at most %d and none", len(got.Samples), len(got.Events), mapHistoryCap)
	}
	// After a sleep the first interval is not averaged over the night.
	r.now = r.now.Add(8 * time.Hour)
	r.tick(moved("_xray_solo", "x", 2, 0, 1000))
	got = r.render(0)
	if len(got.Samples) != 1 || got.Samples[0].Flows[0].Down != 100 {
		t.Errorf("after sleep: %+v", got.Samples)
	}
}

func TestMapHistoryOutages(t *testing.T) {
	r := newHistRig()
	kinds := func() (out []string) {
		for _, e := range r.render(0).Events {
			out = append(out, e.Kind+" "+e.Name)
		}
		return out
	}
	r.h.upstreamEdge(ipc.MapEventDown, "_xray_m") // never carried anything
	r.standing["_xray_m"] = ipc.MapHopDTO{State: ipc.MapHopDown}
	r.tick()
	if k := kinds(); len(k) != 0 || len(r.h.downNow()) != 0 {
		t.Fatalf("an unused upstream made news: %v %v", k, r.h.downNow())
	}
	delete(r.standing, "_xray_m")

	r.tick(moved("_xray_m", "a.spotify.com", 1, 5, 5))
	r.h.upstreamEdge(ipc.MapEventDown, "_xray_m")
	r.now = r.now.Add(5 * time.Second)
	r.h.upstreamEdge(ipc.MapEventUp, "_xray_m")
	if k := kinds(); len(k) != 0 {
		t.Fatalf("a 5 s blip was marked: %v", k)
	}

	r.h.upstreamEdge(ipc.MapEventDown, "_xray_m")
	r.standing["_xray_m"] = ipc.MapHopDTO{State: ipc.MapHopDown}
	r.tick()
	r.tick()
	delete(r.standing, "_xray_m")
	r.h.upstreamEdge(ipc.MapEventUp, "_xray_m")
	r.h.upstreamEdge(ipc.MapEventUp, "_xray_m") // breaker closing after the outage ended
	k := kinds()
	if len(k) != 2 || k[0] != "down m" || k[1] != "up m" {
		t.Fatalf("events = %v, want down m, up m", k)
	}
	ss := r.render(0).Samples
	last := ss[len(ss)-1]
	if len(last.Down) != 1 || last.Down[0].Label != "m" || last.Down[0].City != "Amsterdam" {
		t.Errorf("down in the sample = %+v, want m at its exit", last.Down)
	}
}

// A connection that opened and closed between two samples still counts,
// and nothing is counted twice.
func TestLiveDeltas(t *testing.T) {
	l := newLiveConns(nil)
	up, far := tcpPair(t)
	client, _ := tcpPair(t)
	send := func(c io.Writer, n int) {
		if _, err := c.Write(make([]byte, n)); err != nil {
			t.Fatal(err)
		}
		_, _ = io.ReadFull(far, make([]byte, n))
	}
	tr, untrack := l.trackFlow("a", connFlow{Host: "x", DestIP: netip.MustParseAddr("1.2.3.4")}, client, up)
	send(tr, 100)
	if d := l.deltas(); len(d) != 1 || d[0].bytes.up != 0 {
		t.Fatalf("first call = %+v, want only a baseline", d)
	}
	send(tr, 30)
	if d := l.deltas(); d[0].bytes.up != 30 {
		t.Fatalf("second call = %+v, want 30 bytes", d)
	}
	send(tr, 7)
	untrack()
	d := l.deltas()
	if len(d) != 1 || d[0].bytes.up != 7 || d[0].open {
		t.Fatalf("after close = %+v, want the last 7 bytes", d)
	}
	if d := l.deltas(); len(d) != 0 {
		t.Fatalf("counted twice: %+v", d)
	}
}

// While em-wall is on, "direct" means neither routed nor leaking.
func TestUnrouted(t *testing.T) {
	d := &handlerDeps{proxyTun: "utun9"}
	d.leaks = newLeakWatch(d)
	leak := directFlow{iface: "en0", app: "Telegram", remote: netip.MustParseAddr("149.154.167.51")}
	d.leaks.found = map[string]*leakFinding{"Telegram|149.154.167.51": {}}
	m := &mapService{d: d}
	got := m.unrouted([]directFlow{
		{iface: "en0", app: "Safari", remote: ipNyc},
		{iface: "utun9", app: "Spotify", remote: ipFake}, // our tunnel
		{iface: "utun3", app: "Slack", remote: ipNyc},    // an interface rule
		leak,
	}, map[int64]mapRule{1: {iface: "utun3"}, 2: {iface: "xray:m"}})
	if len(got) != 1 || got[0].app != "Safari" {
		t.Errorf("got %+v, want only Safari", got)
	}
}

package main

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/ehsan/em-wall/core/geo"
	"github.com/ehsan/em-wall/core/ipc"
)

// Real `nettop -L 1 -n -x -J interface,bytes_in,bytes_out -t external`
// output shape.
const nettopSample = `,interface,bytes_in,bytes_out,
apsd.578,,55744,33039,
tcp4 172.20.10.2:64656<->17.57.145.136:5223,en0,29077,20637,
usbmuxd.581,,58188,42405,
tcp6 fe80::10b8:2dd3:bdfd:fd53%en0.60124<->fe80::28c5:38ff:fe3f:ad64%en0.63398,en0,58188,42405,
mDNSResponder.683,,17266712,12994477,
udp6 *.5353<->*.*,en0,9708086,6384229,
udp4 *:5353<->*:*,en0,7558626,6610248,
Google Chrome H.10387,,6622175,85753,
tcp6 2402:1980:9b7:36c7:958f:cbef:d6aa:8c19.55080<->2404:6800:4001:818::2001.443,en0,109101,2867,
udp4 172.20.10.2:50000<->142.250.1.1:443,utun7,1000,200,
tcp4 172.20.10.2:50001<->192.168.1.10:8080,en0,5,5,
tcp4 172.20.10.2:50002<->198.18.0.7:443,utun7,5,5,
em-wall-xray.26836,,22196162,18086621,
tcp4 172.20.10.2:50003<->45.1.2.3:443,en0,10,10,
`

func TestParseNettop(t *testing.T) {
	var got []directConn
	open := 0
	for _, c := range parseNettop([]byte(nettopSample)) {
		if c.open {
			open++
			continue
		}
		got = append(got, c)
	}
	if open != 2 {
		t.Errorf("%d unconnected UDP sockets, want mDNSResponder's two", open)
	}
	if c := got[2]; !c.udp || c.port != 443 || got[1].udp || got[1].port != 443 {
		t.Errorf("ports and protocols: %+v", got)
	}
	want := []struct {
		proc   string
		pid    int
		iface  string
		remote string
	}{
		{"apsd", 578, "en0", "17.57.145.136"},
		{"Google Chrome H", 10387, "en0", "2404:6800:4001:818::2001"},
		{"Google Chrome H", 10387, "utun7", "142.250.1.1"},
		{"em-wall-xray", 26836, "en0", "45.1.2.3"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d conns %+v, want %d (link-local, wildcard, LAN and FakeIP dropped)", len(got), got, len(want))
	}
	for i, w := range want {
		if got[i].proc != w.proc || got[i].pid != w.pid || got[i].iface != w.iface || got[i].remote.String() != w.remote {
			t.Errorf("conn %d = %s/%d/%s, want %s/%d/%s", i, got[i].proc, got[i].pid, got[i].remote, w.proc, w.pid, w.remote)
		}
	}
}

func TestAppName(t *testing.T) {
	cases := map[string]string{
		"/Applications/Google Chrome.app/Contents/Frameworks/Google Chrome Framework.framework/Helpers/Google Chrome Helper.app/Contents/MacOS/Google Chrome Helper": "Google Chrome",
		"/usr/libexec/apsd": "apsd",
		"/System/Applications/Stocks.app/Contents/MacOS/Stocks": "Stocks",
	}
	for in, want := range cases {
		if got := appName(in); got != want {
			t.Errorf("appName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDirectSamplerRates(t *testing.T) {
	out := []byte(nettopSample)
	s := newDirectSampler()
	s.run = func(context.Context) ([]byte, error) { return out, nil }
	s.names = func(_ context.Context, pids []int) map[int]string {
		m := map[int]string{}
		for _, p := range pids {
			switch p {
			case 10387:
				m[p] = "Google Chrome"
			case 26836:
				m[p] = "em-wall-xray"
			}
		}
		return m
	}
	t0 := time.Unix(1000, 0)
	first := s.sample(context.Background(), t0)
	for _, f := range first {
		if f.app == "em-wall-xray" {
			t.Fatal("em-wall's own sockets must not be drawn")
		}
		if f.rateIn != 0 || f.rateOut != 0 {
			t.Fatalf("first sample has no baseline, got rate %+v", f)
		}
	}
	if len(first) != 3 {
		t.Fatalf("got %d flows, want 3", len(first))
	}
	// Two seconds later Chrome's QUIC socket moved 4000 bytes in.
	out = []byte(`,interface,bytes_in,bytes_out,
Google Chrome H.10387,,0,0,
udp4 172.20.10.2:50000<->142.250.1.1:443,utun7,5000,200,
`)
	second := s.sample(context.Background(), t0.Add(2*time.Second))
	if len(second) != 1 || second[0].app != "Google Chrome" || second[0].rateIn != 2000 || second[0].rateOut != 0 {
		t.Fatalf("second sample = %+v, want Google Chrome at 2000 B/s in", second)
	}
}

type fixedLocator map[netip.Addr]geo.Location

func (f fixedLocator) Locate(a netip.Addr) (geo.Location, bool) { l, ok := f[a]; return l, ok }

func TestBuildDirectFlows(t *testing.T) {
	g1, g2 := netip.MustParseAddr("142.250.1.1"), netip.MustParseAddr("142.250.1.2")
	other := netip.MustParseAddr("8.8.4.4")
	loc := fixedLocator{
		g1: {Country: "US", City: "Mountain View", Precision: "city", Org: "Google LLC"},
		g2: {Country: "US", City: "Mountain View", Precision: "city", Org: "Google LLC"},
	}
	you := ipc.MapHopDTO{Role: ipc.MapHopYou, Label: "You"}
	flows := buildDirectFlows([]directFlow{
		{app: "Google Chrome", remote: g1, in: 100, rateIn: 50},
		{app: "Google Chrome", remote: g2, in: 900, rateIn: 10},
		{app: "Google Chrome", remote: other, in: 1},
	}, you, loc, nil, nil)
	if len(flows) != 2 {
		t.Fatalf("got %d flows, want 2 (same app + city merge; unplaced stays apart)", len(flows))
	}
	f := flows[0]
	if !f.Direct || f.Group != "app:Google Chrome" || f.Conns != 2 || f.RateDown != 60 {
		t.Fatalf("flow = %+v", f)
	}
	if len(f.Hops) != 2 || f.Hops[0].Role != ipc.MapHopYou || f.Hops[1].IP != g2.String() || f.Hops[1].Label != "Google LLC" {
		t.Fatalf("hops = %+v, want you → busiest address labelled by org", f.Hops)
	}
}

func TestBuildDirectFlowsGroups(t *testing.T) {
	spA, spB := netip.MustParseAddr("35.186.224.1"), netip.MustParseAddr("151.101.2.1")
	tg := netip.MustParseAddr("149.154.167.51")
	web := netip.MustParseAddr("142.250.1.9")
	place := geo.Location{Country: "DE", City: "Frankfurt", Precision: "city", Org: "Google LLC"}
	loc := fixedLocator{spA: place, spB: place, tg: place, web: place}
	defs := []mapGroupDef{
		{mapGroup: mapGroup{key: "telegram", name: "Telegram", color: "#229ed9"}, patterns: []string{"*.telegram.org", "149.154.160.0/20"}},
		{mapGroup: mapGroup{key: "google", name: "Google (all)", color: "#ea4335"}, patterns: []string{"*.google.com"}},
		{mapGroup: mapGroup{key: "spotify", name: "Spotify", color: "#1db954"}, patterns: []string{"*.spotify.com", "*.scdn.co"}},
	}
	names := map[netip.Addr]string{spB: "audio-fa.scdn.co"}
	you := ipc.MapHopDTO{Role: ipc.MapHopYou, Label: "You"}
	flows := buildDirectFlows([]directFlow{
		{app: "Spotify", remote: spA, in: 10},        // by app name
		{app: "Google Chrome", remote: spB, in: 20},  // by answered name
		{app: "Telegram Desktop", remote: tg, in: 5}, // by IP pattern
		{app: "Google Chrome", remote: web, in: 1},   // nothing: Chrome isn't Google
	}, you, loc, func(a netip.Addr) string { return names[a] }, newDirectGroups(defs))

	by := map[string]ipc.MapFlowDTO{}
	for _, f := range flows {
		by[f.Group] = f
	}
	if len(flows) != 3 {
		t.Fatalf("got %d flows %+v, want spotify, telegram, app:Google Chrome", len(flows), flows)
	}
	sp := by["spotify"]
	if sp.Conns != 2 || sp.GroupName != "Spotify" || sp.GroupColor != "#1db954" {
		t.Fatalf("spotify flow = %+v", sp)
	}
	if len(sp.Apps) != 2 || sp.Apps[0] != "Google Chrome" {
		t.Fatalf("spotify apps = %v", sp.Apps)
	}
	if !contains(sp.Hosts, "audio-fa.scdn.co") {
		t.Fatalf("spotify hosts = %v, want the answered name", sp.Hosts)
	}
	if by["telegram"].Conns != 1 {
		t.Fatalf("telegram flow missing: %+v", flows)
	}
	if f := by["app:Google Chrome"]; f.Conns != 1 || len(f.Apps) != 0 {
		t.Fatalf("chrome flow = %+v", f)
	}
}

func TestGroupAppNames(t *testing.T) {
	got := groupAppNames(mapGroupDef{mapGroup: mapGroup{key: "anthropic", name: "Claude / Anthropic"}})
	if strings.Join(got, ",") != "anthropic,claude,anthropic" {
		t.Fatalf("got %v", got)
	}
	got = groupAppNames(mapGroupDef{mapGroup: mapGroup{key: "custom:my-vpn", name: "Google (all)"}})
	if strings.Join(got, ",") != "myvpn,google" { // "(all)" isn't a name
		t.Fatalf("got %v", got)
	}
}

func TestGroupAppNamesParenList(t *testing.T) {
	got := groupAppNames(mapGroupDef{mapGroup: mapGroup{key: "meta", name: "Meta (Facebook / Instagram / WhatsApp)"}})
	if strings.Join(got, ",") != "meta,meta,facebook,instagram,whatsapp" {
		t.Fatalf("got %v", got)
	}
	if got := groupAppNames(mapGroupDef{mapGroup: mapGroup{key: "zoom", name: "Zoom"}}); !contains(got, "zoomus") {
		t.Fatalf("zoom names = %v, want the zoom.us alias", got)
	}
}

func TestAnswerCache(t *testing.T) {
	c := newAnswerCache()
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }
	a := netip.MustParseAddr("1.2.3.4")
	c.Answer("x.example.com", []netip.Addr{a})
	if c.name(a) != "x.example.com" {
		t.Fatal("name not kept")
	}
	now = now.Add(answerKeep)
	if c.name(a) != "" {
		t.Fatal("expired name still answered")
	}
}

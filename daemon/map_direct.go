package main

import (
	"bufio"
	"bytes"
	"context"
	"hash/fnv"
	"net/netip"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ehsan/em-wall/core/geo"
	"github.com/ehsan/em-wall/core/ipc"
	"github.com/ehsan/em-wall/core/rules"
)

// While em-wall is switched off (pause.go) nothing goes through it, so the
// map's usual source — the splices in liveConns — is empty. The map then
// shows the machine's direct connections instead, read from the system's
// per-connection table: `nettop` gives every socket with its process and
// cumulative byte counters, so two polls in a row give rates. Hostnames
// come only from answers em-wall handed out earlier (dns_answers.go), so a
// flow is a group — or, failing that, an app — and a place: You → the
// remote address, labelled by name or by its network owner (ASN org).

const (
	directSampleTimeout = 3 * time.Second
	directHostsCap      = mapHostsCap
)

// directConn is one socket from the system table.
type directConn struct {
	key     string // proto + local + remote: identity across samples
	proc    string // nettop's (truncated) process name
	pid     int
	iface   string // the interface the socket leaves by ("en0", "utun5")
	remote  netip.Addr
	in, out int64 // cumulative bytes
	udp     bool
	port    uint16 // remote port
	// open: an unconnected UDP socket, so remote is unset. udpPlacer
	// (map_udp.go) fills it in, with the rates.
	open            bool
	rateIn, rateOut float64
}

// directSampler runs nettop and turns successive samples into rates.
type directSampler struct {
	run   func(ctx context.Context) ([]byte, error)            // nettop; tests replace it
	names func(ctx context.Context, pids []int) map[int]string // pid → app; tests replace it
	// place finds where unconnected UDP sockets (calls) go; nil leaves them
	// out, as the leak detector does.
	place *udpPlacer

	mu     sync.Mutex
	prev   map[string][2]int64 // key → in, out at prevAt
	prevAt time.Time
	apps   map[int]string // pid → app name, pruned to live pids
}

func newDirectSampler() *directSampler {
	return &directSampler{run: runNettop, names: appNamesForPids, apps: map[int]string{}}
}

func runNettop(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, directSampleTimeout)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/bin/nettop", "-L", "1", "-n", "-x",
		"-J", "interface,bytes_in,bytes_out", "-t", "external").Output()
}

// appBundleRe takes the outermost .app in an executable path, so a helper
// deep inside "Google Chrome.app/…/Google Chrome Helper.app" counts as
// Google Chrome.
var appBundleRe = regexp.MustCompile(`/([^/]+)\.app/`)

// appNamesForPids resolves pids to app names with one ps call.
func appNamesForPids(ctx context.Context, pids []int) map[int]string {
	out := map[int]string{}
	if len(pids) == 0 {
		return out
	}
	list := make([]string, len(pids))
	for i, p := range pids {
		list[i] = strconv.Itoa(p)
	}
	ctx, cancel := context.WithTimeout(ctx, directSampleTimeout)
	defer cancel()
	b, err := exec.CommandContext(ctx, "/bin/ps", "-o", "pid=,comm=", "-p", strings.Join(list, ",")).Output()
	if err != nil && len(b) == 0 {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		out[pid] = appName(strings.Join(f[1:], " "))
	}
	return out
}

// appName turns an executable path into what a person calls the app.
func appName(path string) string {
	if m := appBundleRe.FindStringSubmatch(path); m != nil {
		return m[1]
	}
	return filepath.Base(path)
}

// parseNettop reads `nettop -L 1 -x -J interface,bytes_in,bytes_out` CSV:
// a header naming the columns, then a process line "name.pid,…" followed by
// its sockets "tcp4 10.0.0.2:5000<->1.2.3.4:443,en0,in,out,". Columns are
// found by the header, so a missing one (an older -J list) reads as empty.
// Sockets whose remote end is not a public address (LAN, loopback,
// multicast, wildcard, FakeIP) are left out, except unconnected UDP ones,
// marked open.
func parseNettop(b []byte) []directConn {
	var out []directConn
	col := map[string]int{}
	proc, pid := "", 0
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Split(strings.TrimSpace(sc.Text()), ",")
		if len(f) < 2 {
			continue
		}
		if f[0] == "" { // header
			for i, name := range f {
				if name != "" {
					col[name] = i
				}
			}
			continue
		}
		field := func(name string) string {
			if i, ok := col[name]; ok && i < len(f) {
				return f[i]
			}
			return ""
		}
		name := f[0]
		sp := strings.IndexByte(name, ' ')
		proto := ""
		if sp > 0 {
			proto = name[:sp]
		}
		switch proto {
		case "tcp4", "tcp6", "udp4", "udp6":
		default:
			// Process line: the pid follows the last dot.
			proc, pid = "", 0
			if dot := strings.LastIndexByte(name, '.'); dot > 0 {
				if p, err := strconv.Atoi(name[dot+1:]); err == nil {
					proc, pid = name[:dot], p
				}
			}
			continue
		}
		if pid == 0 {
			continue
		}
		in, err1 := strconv.ParseInt(field("bytes_in"), 10, 64)
		outB, err2 := strconv.ParseInt(field("bytes_out"), 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		ends := strings.SplitN(name[sp+1:], "<->", 2)
		if len(ends) != 2 {
			continue
		}
		c := directConn{key: name, proc: proc, pid: pid, iface: field("interface"),
			in: in, out: outB, udp: proto[:3] == "udp"}
		if c.udp && strings.HasPrefix(ends[1], "*") {
			// Not unique by itself: every app listens on *:5353.
			c.open, c.key = true, strconv.Itoa(pid)+"|"+name
			out = append(out, c)
			continue
		}
		var ok bool
		c.remote, c.port, ok = nettopAddr(ends[1], proto[3] == '6')
		if !ok || !publicRemote(c.remote) {
			continue
		}
		out = append(out, c)
	}
	return out
}

// nettopAddr parses one endpoint: "1.2.3.4:443" for v4, "2001:db8::1.443"
// (port after the last dot, optional %zone) for v6.
func nettopAddr(s string, v6 bool) (netip.Addr, uint16, bool) {
	sep := ":"
	if v6 {
		sep = "."
	}
	i := strings.LastIndex(s, sep)
	if i <= 0 {
		return netip.Addr{}, 0, false
	}
	host := s[:i]
	if z := strings.IndexByte(host, '%'); z >= 0 {
		host = host[:z]
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, 0, false
	}
	port, _ := strconv.ParseUint(s[i+1:], 10, 16)
	return a.Unmap(), uint16(port), true
}

func publicRemote(a netip.Addr) bool {
	return a.IsGlobalUnicast() && !a.IsPrivate() && !fakeIPPrefix.Contains(a) &&
		!cgnatPrefix.Contains(a)
}

var cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")

// ownProcess: em-wall's own sockets (daemon, xray probes) aren't the
// user's traffic.
func ownProcess(app string) bool {
	return app == "em-walld" || strings.HasPrefix(app, "em-wall-xray") || app == "em-wall"
}

// directFlow is one socket with its app and current rate.
type directFlow struct {
	iface           string
	app             string
	remote          netip.Addr // invalid = the system doesn't say (a call's socket)
	quic            bool
	call            string // callService* when this is a call's media
	in, out         int64
	rateIn, rateOut float64
}

func (s *directSampler) sample(ctx context.Context, now time.Time) []directFlow {
	raw, err := s.run(ctx)
	if err != nil && len(raw) == 0 {
		return nil
	}
	conns := parseNettop(raw)

	s.mu.Lock()
	defer s.mu.Unlock()
	conns = s.placed(now, conns)
	live := map[int]bool{}
	var missing []int
	for _, c := range conns {
		if !live[c.pid] {
			live[c.pid] = true
			if _, ok := s.apps[c.pid]; !ok {
				missing = append(missing, c.pid)
			}
		}
	}
	if len(missing) > 0 {
		for pid, name := range s.names(ctx, missing) {
			s.apps[pid] = name
		}
	}
	for pid := range s.apps {
		if !live[pid] {
			delete(s.apps, pid)
		}
	}

	elapsed := now.Sub(s.prevAt).Seconds()
	next := make(map[string][2]int64, len(conns))
	out := make([]directFlow, 0, len(conns))
	for _, c := range conns {
		app := s.apps[c.pid]
		if app == "" {
			app = c.proc
			s.apps[c.pid] = app // ps had no answer; don't ask every poll
		}
		if ownProcess(app) {
			continue
		}
		f := directFlow{app: app, iface: c.iface, remote: c.remote, in: c.in, out: c.out,
			quic: c.udp && c.port == 443, rateIn: c.rateIn, rateOut: c.rateOut}
		if c.udp && !f.quic {
			f.call = callAddr(c.remote)
		}
		if c.open {
			out = append(out, f)
			continue
		}
		if p, ok := s.prev[c.key]; ok && elapsed > 0 && elapsed < 30 {
			if d := c.in - p[0]; d > 0 {
				f.rateIn = float64(d) / elapsed
			}
			if d := c.out - p[1]; d > 0 {
				f.rateOut = float64(d) / elapsed
			}
		}
		next[c.key] = [2]int64{c.in, c.out}
		out = append(out, f)
	}
	s.prev, s.prevAt = next, now
	return out
}

// placed settles the unconnected UDP sockets in conns: placed, or left out.
func (s *directSampler) placed(now time.Time, conns []directConn) []directConn {
	out := conns[:0]
	for _, c := range conns {
		if !c.open || (s.place != nil && !ownProcess(c.proc) && c.proc != "mDNSResponder") {
			out = append(out, c)
		}
	}
	if s.place == nil {
		return out
	}
	return s.place.place(now, out)
}

// directPalette colours apps; picked by name hash so a colour is stable
// across polls and launches.
var directPalette = []string{
	"#6ea8ff", "#5fd07a", "#ffc857", "#ff8f6b", "#b48cff",
	"#4fd1c5", "#f48fb1", "#a3e635", "#fbbf24", "#93c5fd",
}

func appColor(app string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(app))
	return directPalette[h.Sum32()%uint32(len(directPalette))]
}

// directGroups credits a direct socket to a group, so one service's
// sockets fold into one flow drawn with the group's icon instead of a row
// per app and address. In order:
//
//  1. the address itself, against groups' IP patterns (Telegram's DCs);
//  2. the name dnsAnswers last handed that address out for, against the
//     groups' name patterns;
//  3. the app, when its name is the group's ("Spotify", "Telegram").
//
// Name patterns are tried in group order (curated first, then custom), the
// same order the proxied map attributes rules in. The app match is exact,
// never a prefix: "Google Chrome" isn't the Google group — its traffic is
// every site.
type directGroups struct {
	defs  []mapGroupDef
	byApp map[string]mapGroup
	memo  map[string]directMatch // per call: host/IP → group
}

type directMatch struct {
	g  mapGroup
	ok bool
}

func newDirectGroups(defs []mapGroupDef) *directGroups {
	g := &directGroups{defs: defs, byApp: map[string]mapGroup{}, memo: map[string]directMatch{}}
	for i := len(defs) - 1; i >= 0; i-- { // earlier groups win a shared name
		d := defs[i]
		for _, n := range groupAppNames(d) {
			g.byApp[n] = d.mapGroup
		}
	}
	return g
}

// groupAppNames are the app names a group answers to: its key and each
// "/"-separated part of its display name, a parenthesised list included
// ("Claude / Anthropic" → claude, anthropic; "Meta (Facebook / Instagram /
// WhatsApp)" → meta, facebook, instagram, whatsapp), plus appAliases.
func groupAppNames(d mapGroupDef) []string {
	var out []string
	add := func(s string) {
		if n := normAppName(s); len(n) >= 3 && n != "all" {
			out = append(out, n)
		}
	}
	key := d.key
	if i := strings.IndexByte(key, ':'); i >= 0 {
		key = key[i+1:] // custom:NAME
	}
	add(key)
	name := strings.NewReplacer("(", "/", ")", "/").Replace(d.name)
	for _, part := range strings.Split(name, "/") {
		add(part)
	}
	out = append(out, appAliases[d.key]...)
	return out
}

// appAliases: apps whose name isn't their service's ("zoom.us").
var appAliases = map[string][]string{
	"zoom":       {"zoomus"},
	"steam":      {"steamhelper", "steamwebhelper"},
	"cloudflare": {"cloudflarewarp"},
}

func normAppName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (g *directGroups) matchKey(key string) (mapGroup, bool) {
	if g == nil || key == "" {
		return mapGroup{}, false
	}
	if m, ok := g.memo[key]; ok {
		return m.g, m.ok
	}
	var m directMatch
	for _, d := range g.defs {
		for _, p := range d.patterns {
			if rules.MatchKey(p, key) {
				m = directMatch{g: d.mapGroup, ok: true}
				break
			}
		}
		if m.ok {
			break
		}
	}
	g.memo[key] = m
	return m.g, m.ok
}

// group returns the socket's group; host is the name its address was
// answered for ("" = unknown).
func (g *directGroups) group(remote netip.Addr, host, app string) (mapGroup, bool) {
	if g == nil {
		return mapGroup{}, false
	}
	if remote.IsValid() {
		if mg, ok := g.matchKey(remote.String()); ok {
			return mg, true
		}
	}
	if mg, ok := g.matchKey(host); ok {
		return mg, true
	}
	mg, ok := g.byApp[normAppName(app)]
	return mg, ok
}

// buildDirectFlows groups direct sockets by group (else app) and
// destination place. names gives the hostname an address was answered for
// (nil = none known); groups may be nil.
func buildDirectFlows(conns []directFlow, you ipc.MapHopDTO, loc geo.Locator, names func(netip.Addr) string, groups *directGroups) []ipc.MapFlowDTO {
	type bucket struct {
		dto      ipc.MapFlowDTO
		hosts    map[string]int64
		apps     map[string]int64
		dest     netip.Addr
		destLoc  geo.Location
		destBest int64
	}
	buckets := map[string]*bucket{}
	for _, c := range conns {
		var l geo.Location
		host := ""
		if c.remote.IsValid() {
			l, _ = loc.Locate(c.remote)
			if names != nil {
				host = names(c.remote)
			}
		}
		mg, grouped := callGroups[c.call]
		if !grouped {
			mg, grouped = groups.group(c.remote, host, c.app)
		}
		var key string
		if grouped {
			key = "g\x00" + mg.key + "\x00" + c.call
		} else {
			key = "a\x00" + c.app
		}
		key += "\x00" + l.Country + "\x00" + l.City
		if l.Precision == "" {
			key += "\x00" + c.remote.String() // unplaced: one flow per address
		}
		b := buckets[key]
		if b == nil {
			dto := ipc.MapFlowDTO{
				Group: "app:" + c.app, GroupName: c.app, GroupColor: appColor(c.app),
				Iface: "direct", Direct: true, Call: c.call,
			}
			if grouped {
				dto.Group, dto.GroupName, dto.GroupColor = mg.key, mg.name, mg.color
				if dto.GroupColor == "" {
					dto.GroupColor = appColor(mg.name)
				}
			}
			b = &bucket{dto: dto, hosts: map[string]int64{}, apps: map[string]int64{}}
			buckets[key] = b
		}
		b.dto.Conns++
		if c.quic {
			b.dto.Quic++
		}
		b.dto.RateDown += c.rateIn
		b.dto.RateUp += c.rateOut
		b.dto.BytesDown += c.in
		b.dto.BytesUp += c.out
		bytes := c.in + c.out
		label := host
		if label == "" && c.remote.IsValid() {
			label = c.remote.String()
			if l.Org != "" {
				label = l.Org + " · " + label
			}
		}
		if label != "" {
			b.hosts[label] += bytes + 1 // +1: an idle socket still lists
		}
		b.apps[c.app] += bytes + 1
		if !b.dest.IsValid() || bytes > b.destBest {
			b.dest, b.destLoc, b.destBest = c.remote, l, bytes
		}
	}
	out := make([]ipc.MapFlowDTO, 0, len(buckets))
	for _, b := range buckets {
		dest := ipc.MapHopDTO{Role: ipc.MapHopDest}
		if b.dest.IsValid() {
			dest.IP, dest.Label = b.dest.String(), b.dest.String()
		}
		if b.destLoc.Precision != "" {
			fillLocation(&dest, b.destLoc)
		}
		if b.destLoc.Org != "" {
			dest.Label = b.destLoc.Org
		}
		b.dto.Hops = []ipc.MapHopDTO{you, dest}
		b.dto.Hosts = topHosts(b.hosts, directHostsCap)
		if !strings.HasPrefix(b.dto.Group, "app:") {
			b.dto.Apps = topHosts(b.apps, directHostsCap)
		}
		out = append(out, b.dto)
	}
	sort.Slice(out, func(i, j int) bool {
		ri, rj := out[i].RateUp+out[i].RateDown, out[j].RateUp+out[j].RateDown
		if ri != rj {
			return ri > rj
		}
		bi, bj := out[i].BytesUp+out[i].BytesDown, out[j].BytesUp+out[j].BytesDown
		if bi != bj {
			return bi > bj
		}
		return flowSortKey(out[i]) < flowSortKey(out[j])
	})
	if len(out) > mapFlowsCap {
		out = out[:mapFlowsCap]
	}
	return out
}

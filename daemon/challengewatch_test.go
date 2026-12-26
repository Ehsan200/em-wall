package main

import (
	"context"
	"errors"
	"io"
	"maps"
	"net"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/ehsan/em-wall/core/challenge"
	"github.com/ehsan/em-wall/core/decision"
	"github.com/ehsan/em-wall/core/rules"
)

const cfCheck = "challenges.cloudflare.com"

// challengeRig is a watch over a real store + engine whose probe answers
// from a table (host → provider key) and records what it was asked.
type challengeRig struct {
	t *testing.T
	d *handlerDeps
	w *challengeWatch

	mu      sync.Mutex
	now     time.Time
	answers map[string]string
	broken  map[string]bool // hosts that don't answer
	hang    map[string]bool // hosts whose probe never ends
	probed  map[string]int
	through map[string]string
}

func newChallengeRig(t *testing.T, answers map[string]string) *challengeRig {
	t.Helper()
	rig := &challengeRig{t: t, d: newTestDeps(t), now: time.Unix(1_800_000_000, 0), answers: answers,
		broken: map[string]bool{}, hang: map[string]bool{}, probed: map[string]int{}, through: map[string]string{}}
	w := newChallengeWatch()
	w.d, w.now = rig.d, func() time.Time { rig.mu.Lock(); defer rig.mu.Unlock(); return rig.now }
	w.probeFn = func(ctx context.Context, host, up string) (string, error) {
		rig.mu.Lock()
		rig.probed[host]++
		rig.through[host] = up
		answer, broken, hang := rig.answers[host], rig.broken[host], rig.hang[host]
		rig.mu.Unlock()
		if hang {
			<-ctx.Done()
			return "", ctx.Err()
		}
		if broken {
			return "", errors.New("no answer")
		}
		return answer, nil
	}
	rig.w, rig.d.challenges = w, w
	return rig
}

func (rig *challengeRig) rule(pattern string, action rules.Action, iface string) {
	rig.t.Helper()
	if _, err := rig.d.store.Add(context.Background(), rules.Rule{Pattern: pattern, Action: action, Interface: iface, Enabled: true}); err != nil {
		rig.t.Fatalf("add %s: %v", pattern, err)
	}
	reload(rig.t, rig.d)
}

func (rig *challengeRig) pass(d time.Duration) {
	rig.mu.Lock()
	rig.now = rig.now.Add(d)
	rig.mu.Unlock()
}

// visit notes a proxied connection to host carried by used.
func (rig *challengeRig) visit(host, used string, binding ...string) {
	if len(binding) == 0 {
		binding = []string{used}
	}
	rig.w.visited(host, 443, binding, used)
	rig.pass(time.Second)
}

// probes waits for running probes to end and returns how often each host was
// asked.
func (rig *challengeRig) probes() map[string]int {
	rig.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		rig.w.mu.Lock()
		busy := len(rig.w.probing)
		rig.w.mu.Unlock()
		if busy == 0 {
			break
		}
		if time.Now().After(deadline) {
			rig.t.Fatal("a probe never finished")
		}
		time.Sleep(time.Millisecond)
	}
	rig.mu.Lock()
	defer rig.mu.Unlock()
	return maps.Clone(rig.probed)
}

// site changes what a host answers with.
func (rig *challengeRig) site(host, provider string, broken bool) {
	rig.mu.Lock()
	defer rig.mu.Unlock()
	rig.answers[host], rig.broken[host] = provider, broken
}

func (rig *challengeRig) exit(check string) ([]string, string) {
	rig.t.Helper()
	names, site, _ := rig.w.exitFor(context.Background(), check)
	return names, site
}

func (rig *challengeRig) wantExit(check, site string, names ...string) {
	rig.t.Helper()
	if got, s := rig.exit(check); s != site || !reflect.DeepEqual(got, names) {
		rig.t.Fatalf("%s leaves by %v for %q, want %v for %q", check, got, s, names, site)
	}
}

func TestChallengeFollowsTheSite(t *testing.T) {
	rig := newChallengeRig(t, map[string]string{"sandbox.taamir.ae": challenge.Cloudflare, "id.atlassian.com": challenge.AWSWAF})
	rig.visit("Sandbox.Taamir.ae.", "v2rayn")
	rig.visit("fonts.gstatic.com", "_xray_nj1") // loaded by the page, answers normally
	if p := rig.probes(); len(p) != 0 {
		t.Fatalf("probed without a check in sight: %v", p)
	}
	rig.wantExit(cfCheck, "sandbox.taamir.ae", "v2rayn")
	rig.probes()
	if rig.through["sandbox.taamir.ae"] != "v2rayn" {
		t.Errorf("probed through %q, want the member the site used", rig.through["sandbox.taamir.ae"])
	}
	// Another provider's check has nothing to do with this site.
	if _, site, ok := rig.w.exitFor(context.Background(), "abc.eu-west-1.token.awswaf.com"); ok {
		t.Errorf("AWS check followed %s", site)
	}
	rig.visit("id.atlassian.com", "_xray_la1")
	rig.wantExit("abc.eu-west-1.token.awswaf.com", "id.atlassian.com", "_xray_la1")
	rig.wantExit(cfCheck, "sandbox.taamir.ae", "v2rayn")
	if _, _, ok := rig.w.exitFor(context.Background(), "www.cloudflare.com"); ok {
		t.Error("an ordinary Cloudflare name was treated as a check")
	}
}

func TestChallengeMostRecentSiteWins(t *testing.T) {
	rig := newChallengeRig(t, map[string]string{"a.com": challenge.Cloudflare, "b.com": challenge.Cloudflare})
	rig.visit("a.com", "exit-a")
	rig.wantExit(cfCheck, "a.com", "exit-a")
	rig.visit("b.com", "exit-b")
	rig.wantExit(cfCheck, "b.com", "exit-b")
	rig.visit("a.com", "exit-a")
	rig.wantExit(cfCheck, "a.com", "exit-a")
	if p := rig.probes(); p["a.com"] != 1 || p["b.com"] != 1 {
		t.Errorf("known sites probed again: %v", p)
	}
	// The site moved to another exit: its check moves along at once.
	rig.visit("a.com", "exit-c")
	rig.wantExit(cfCheck, "a.com", "exit-c")
}

// A binding's other members are used only when they leave from the same IP.
func TestChallengeSiblingsMustShareTheExit(t *testing.T) {
	rig := newChallengeRig(t, map[string]string{"a.com": challenge.Cloudflare})
	exits := map[string]string{"n1": "89.0.0.1", "n2": "89.0.0.1", "n3": "77.0.0.7"}
	rig.w.exitKey = func(n string) string { return exits[n] }
	rig.visit("a.com", "n1", "n3", "n1", "n2", "unknown")
	rig.wantExit(cfCheck, "a.com", "n1", "n2")
}

func TestChallengeFollowEndsAfterTheVisit(t *testing.T) {
	rig := newChallengeRig(t, map[string]string{"a.com": challenge.Cloudflare})
	open := false
	rig.w.open = func(host string) bool { return open && host == "a.com" }
	rig.visit("a.com", "exit-a")
	rig.wantExit(cfCheck, "a.com", "exit-a")
	rig.pass(challengeFollowFor)
	if _, site := rig.exit(cfCheck); site != "" {
		t.Fatalf("still following %s", site)
	}
	open = true // an HTTP/2 connection from back then is still in use
	rig.wantExit(cfCheck, "a.com", "exit-a")
}

func TestChallengeVerdicts(t *testing.T) {
	rig := newChallengeRig(t, map[string]string{"a.com": challenge.Cloudflare})
	// A miss is asked again when it ages, or when the site left another way:
	// a challenge can depend on the exit's IP.
	rig.visit("plain.com", "exit-a")
	rig.exit(cfCheck)
	rig.visit("plain.com", "exit-a")
	rig.exit(cfCheck)
	if p := rig.probes(); p["plain.com"] != 1 {
		t.Fatalf("fresh miss probed again: %v", p)
	}
	rig.site("plain.com", challenge.Cloudflare, false)
	rig.visit("plain.com", "exit-b")
	rig.wantExit(cfCheck, "plain.com", "exit-b")

	// A probe that gets no answer doesn't erase what is known.
	rig.visit("a.com", "exit-a")
	rig.wantExit(cfCheck, "a.com", "exit-a")
	rig.pass(challengeHitTTL)
	rig.site("a.com", challenge.Cloudflare, true)
	rig.visit("a.com", "exit-a")
	rig.exit(cfCheck)
	if p := rig.probes(); p["a.com"] != 2 {
		t.Errorf("aged verdict not asked again: %v", p)
	}
	rig.wantExit(cfCheck, "a.com", "exit-a")

	// A site that dropped its challenge is forgotten once it says so.
	rig.pass(challengeFailTTL)
	rig.site("a.com", "", false)
	rig.visit("a.com", "exit-a")
	rig.exit(cfCheck)
	rig.probes()
	if _, site := rig.exit(cfCheck); site == "a.com" {
		t.Error("still following a site without a challenge")
	}
}

// A probe that hangs holds the check's connection only for so long.
func TestChallengeWaitIsBounded(t *testing.T) {
	rig := newChallengeRig(t, map[string]string{"a.com": challenge.Cloudflare})
	rig.visit("a.com", "exit-a")
	rig.wantExit(cfCheck, "a.com", "exit-a")
	rig.probes()
	rig.hang["slow.com"] = true
	rig.visit("slow.com", "exit-b")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	names, site, ok := rig.w.exitFor(ctx, cfCheck)
	if !ok || site != "a.com" || names[0] != "exit-a" || time.Since(start) > time.Second {
		t.Fatalf("%v %q %v after %s; want the best known site", names, site, ok, time.Since(start))
	}
}

func TestChallengeDirectAndLiteralInterfaceSites(t *testing.T) {
	rig := newChallengeRig(t, map[string]string{"shop.example.com": challenge.Cloudflare, "bank.example.org": challenge.Cloudflare})
	rig.rule("*.example.org", rules.ActionRoute, "utun7")
	rig.rule("*.proxied.com", rules.ActionRoute, "proxy:p")
	rig.rule("ads.com", rules.ActionBlock, "")
	for _, n := range []string{"x.proxied.com", "ads.com", cfCheck, "printer.local", "1.0.0.10.in-addr.arpa", "localhost"} {
		rig.w.answered(n)
	}
	if len(rig.w.visits) != 0 {
		t.Fatalf("visits = %v; proxied names are noted by their connection, the rest aren't sites", rig.w.visits)
	}
	rig.w.answered("shop.example.com")
	rig.wantExit(cfCheck, "shop.example.com", "_direct")
	rig.pass(time.Second)
	rig.w.answered("bank.example.org")
	rig.wantExit(cfCheck, "bank.example.org", "_direct:utun7")
}

func TestChallengeOverrideBringsTheCheckToTheNetstack(t *testing.T) {
	rig := newChallengeRig(t, nil)
	rig.d.proxyTun = "utun9"
	dec := func(name string) decision.Decision { return rig.d.overrideDecision(name, rig.d.engine.Decide(name)) }

	if got := dec(cfCheck); got.Outcome != decision.OutcomeAllow {
		t.Fatalf("nothing proxied yet, so nothing to follow: %+v", got)
	}
	rig.visit("a.com", "exit-a")
	if got := dec(cfCheck); got.Outcome != decision.OutcomeRoute || got.Interface != "proxy:_direct" {
		t.Fatalf("direct check host: %+v", got)
	}
	if got := dec("www.example.com"); got.Outcome != decision.OutcomeAllow {
		t.Fatalf("another name was touched: %+v", got)
	}
	rig.rule("*.cloudflare.com", rules.ActionRoute, "xray:nj1")
	if got := dec(cfCheck); got.Interface != "xray:nj1" {
		t.Errorf("proxied check host keeps its rule as the fallback: %+v", got)
	}
	rig.rule(cfCheck, rules.ActionRoute, "utun7")
	if got := dec(cfCheck); got.Interface != "proxy:_direct:utun7" {
		t.Errorf("check host on an interface: %+v", got)
	}
	rig.d.engine.SetMode(decision.ModeOff)
	if got := dec(cfCheck); got.Outcome != decision.OutcomeAllow {
		t.Errorf("em-wall is off: %+v", got)
	}
	rig.d.engine.SetMode(decision.ModeOn)
	rig.rule("stun.cloudflare.com", rules.ActionBlock, "")
	if got := dec("stun.cloudflare.com"); got.Outcome != decision.OutcomeBlock {
		t.Errorf("a block rule lost: %+v", got)
	}
}

// Looking the check up starts the probes, so the connection finds the answer.
func TestChallengeLookupStartsProbing(t *testing.T) {
	rig := newChallengeRig(t, map[string]string{"a.com": challenge.Cloudflare})
	rig.visit("a.com", "exit-a")
	rig.d.overrideDecision(cfCheck, rig.d.engine.Decide(cfCheck))
	deadline := time.Now().Add(2 * time.Second)
	for {
		rig.w.mu.Lock()
		known := rig.w.verdicts["a.com"].provider
		rig.w.mu.Unlock()
		if known == challenge.Cloudflare {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no probe after the lookup")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestChallengeListReportsBlockedChecks(t *testing.T) {
	rig := newChallengeRig(t, map[string]string{"a.com": challenge.Cloudflare, "b.com": challenge.AWSWAF})
	rig.visit("a.com", "_xray_nj1")
	rig.exit(cfCheck)
	rig.visit("b.com", directUpstream)
	rig.exit("x.token.awswaf.com")
	rig.visit("plain.com", "p")
	rig.exit(cfCheck)

	res := rig.w.list()
	if !res.Active || len(res.Sites) != 2 || res.Sites[0].Host != "b.com" || res.Sites[1].Host != "a.com" {
		t.Fatalf("sites = %+v", res.Sites)
	}
	if s := res.Sites[1]; s.Exit != "nj1" || len(s.BlockedBy) != 0 || res.Sites[0].Exit != "direct" {
		t.Fatalf("sites = %+v", res.Sites)
	}
	if n := rig.w.blockedCount(); n != 0 {
		t.Fatalf("blocked = %d", n)
	}
	rig.rule(cfCheck, rules.ActionBlock, "")
	res = rig.w.list()
	if by := res.Sites[1].BlockedBy; len(by) != 1 || by[0].Host != cfCheck || by[0].RulePattern != cfCheck || by[0].RuleID == 0 {
		t.Fatalf("blockedBy = %+v", by)
	}
	if n := rig.w.blockedCount(); n != 1 {
		t.Fatalf("blocked = %d", n)
	}
	rig.d.engine.SetMode(decision.ModeOff)
	if res := rig.w.list(); res.Active || len(res.Sites) != 0 {
		t.Fatalf("while off: %+v", res)
	}
}

func TestChallengeVisitsAreBounded(t *testing.T) {
	rig := newChallengeRig(t, nil)
	for i := range challengeVisitCap * 3 {
		rig.visit("h"+strconv.Itoa(i)+".example.com", "p")
	}
	if n := len(rig.w.visits); n > challengeVisitCap {
		t.Fatalf("%d visits kept", n)
	}
	if _, ok := rig.w.visits["h"+strconv.Itoa(challengeVisitCap*3-1)+".example.com"]; !ok {
		t.Error("the newest visit was dropped")
	}
}

func TestChallengeWatchNilSafe(t *testing.T) {
	var w *challengeWatch
	w.Answer("x.com", nil)
	w.visited("x.com", 443, nil, "p")
	w.expect()
	if _, _, ok := w.exitFor(context.Background(), cfCheck); ok || w.blockedCount() != 0 || len(w.list().Sites) != 0 {
		t.Error("nil watch reported something")
	}
}

// ---- through the forwarder ----

// recordingDialer stands in for the direct upstream.
type recordingDialer struct {
	mu    sync.Mutex
	asked []string
	to    string
}

func (r *recordingDialer) dial(name string) (dialContext, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		r.mu.Lock()
		r.asked = append(r.asked, name+" "+network+" "+addr)
		r.mu.Unlock()
		return (&net.Dialer{}).DialContext(ctx, network, r.to)
	}, nil
}

// The check's connection goes through the site's member although its own
// rule names another, and teaches the sticky bindings nothing.
func TestForwarderSendsTheCheckThroughTheSitesExit(t *testing.T) {
	compressTCPTimers(t)
	fakeIP := net.IPv4(198, 18, 0, 9)
	pf := tcpTestForwarder(t, fakeIP, cfCheck, []string{"own", "site"},
		map[string]int{"own": startStubSOCKS5TCP(t, stubTCPHealthy), "site": startStubSOCKS5TCP(t, stubTCPHealthy)})
	pf.table.Record(fakeIP, cfCheck, []string{"own"}, time.Minute, 1)
	rig := newChallengeRig(t, map[string]string{"a.com": challenge.Cloudflare})
	rig.visit("a.com", "site")
	pf.checks = rig.w

	entry, ok := pf.table.Lookup(fakeIP)
	if !ok {
		t.Fatal("no table entry")
	}
	got := pf.followSite(entry)
	if !got.Pinned || !reflect.DeepEqual(got.ProxyNames, []string{"site"}) {
		t.Fatalf("entry = %+v", got)
	}
	if k := pathKey(got, "k"); k == pathKey(entry, "k") {
		t.Error("a check's health must be kept per exit")
	}
	pf.settleBinding(got, "site", got.ProxyNames, nil)
	pf.noteSiteCarried(got, "site")
	if inc := pf.incumbent(entry); inc != "" {
		t.Errorf("the check host now prefers %q", inc)
	}
	other, _ := pf.table.Lookup(fakeIP)
	if other.Pinned || !reflect.DeepEqual(other.ProxyNames, []string{"own"}) {
		t.Errorf("the table entry itself changed: %+v", other)
	}
}

func TestForwarderDirectUpstreamTCP(t *testing.T) {
	compressTCPTimers(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				if n, _ := c.Read(make([]byte, 100)); n > 0 {
					_, _ = c.Write(stubServerHello)
					_, _ = io.Copy(io.Discard, c)
				}
			}()
		}
	}()
	fakeIP := net.IPv4(198, 18, 0, 10)
	pf := tcpTestForwarder(t, fakeIP, cfCheck, nil, nil)
	pf.table.Record(fakeIP, cfCheck, []string{directUpstream}, time.Minute, 1)
	rec := &recordingDialer{to: ln.Addr().String()}
	pf.dialDirect = rec.dial

	up, used, _, err := dialThrough(t, pf, fakeIP, clientHello)
	if err != nil {
		t.Fatal(err)
	}
	defer up.Close()
	if used != directUpstream || len(rec.asked) == 0 || rec.asked[0] != "_direct tcp "+cfCheck+":443" {
		t.Fatalf("used %q, dialed %v; want the name, not the fake address", used, rec.asked)
	}
}

func TestForwarderDirectUpstreamUDP(t *testing.T) {
	compressUDPTimers(t)
	echo, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := echo.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = echo.WriteTo(buf[:n], from)
		}
	}()
	fakeIP := net.IPv4(198, 18, 0, 11)
	pf := udpTestForwarder(t, fakeIP, cfCheck, nil, nil)
	pf.table.Record(fakeIP, cfCheck, []string{directUpstream}, time.Minute, 1)
	pf.dialDirect = (&recordingDialer{to: echo.LocalAddr().String()}).dial

	client, _ := startFlow(t, pf, fakeIP, 51001)
	pump(t, client)
	_ = client.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 64)
	n, err := client.Read(buf)
	if err != nil || string(buf[:n]) != "ping" {
		t.Fatalf("got %q, %v", buf[:n], err)
	}
}

// The direct upstream is never offered, stored or learned from.
func TestDirectUpstreamNames(t *testing.T) {
	for n, want := range map[string]bool{"_direct": true, "_direct:utun3": true, "direct": false, "_directx": false, "nj1": false} {
		if isDirectUpstream(n) != want {
			t.Errorf("isDirectUpstream(%q) = %v", n, !want)
		}
	}
	for n, want := range map[string]string{"_direct": "direct", "_direct:utun3": "utun3"} {
		if got := displayUpstream(n); got != want {
			t.Errorf("displayUpstream(%q) = %q, want %q", n, got, want)
		}
	}
	if got := proxyNamesForInterface("proxy:_direct:utun3"); !reflect.DeepEqual(got, []string{"_direct:utun3"}) {
		t.Errorf("names = %v", got)
	}
	if !(&proxyResolver{}).HasProxy(directUpstream) {
		t.Error("the resolver refuses the direct upstream")
	}
	if _, err := (&handlerDeps{}).dialThrough(context.Background(), ""); err == nil {
		t.Error("an empty name dialed something")
	}
}

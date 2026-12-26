package main

import (
	"context"
	"log"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ehsan/em-wall/core/challenge"
	"github.com/ehsan/em-wall/core/decision"
	"github.com/ehsan/em-wall/core/ipc"
	"github.com/ehsan/em-wall/core/proxy"
	"github.com/ehsan/em-wall/core/xray"
)

// A site's bot check leaves by the same exit as the site.
//
// Cloudflare's managed challenge and AWS WAF's challenge are solved by the
// browser on the provider's own hosts (challenges.cloudflare.com,
// *.awswaf.com), and the result is then handed to the site. Both tie that
// result to the client's IP. If the rules send the site through one exit and
// the check's hosts through another, the site rejects every result and the
// browser loops on "Just a moment…". Every site behind a provider shares the
// same check hosts, so no rule for them can be right for all sites.
//
// So the check's exit is chosen per connection:
//
//  1. Every website connection, and every direct answer, is noted with the
//     exit it left by (visited, Answer).
//  2. Asking for a check host is the sign that a browser is on a challenge
//     page. The sites visited in the last seconds are then asked for "/"
//     through their own exit, headers only: "cf-mitigated: challenge" or
//     "x-amzn-waf-action: challenge" marks a site as challenged by that
//     provider (challenge.Detect). Nothing is probed without that sign.
//  3. A connection to a check host leaves by the exit of the site visited
//     last among those the provider challenges (exitFor), with no fallback to
//     another exit: from there the check could only fail. With no such site,
//     the check host's own rule applies.
//
// The two requests share nothing on the wire (different names, separate TLS,
// "referrer-policy: same-origin"), hence "visited last". Two challenged
// sites loading at the same moment through different exits can be mixed up;
// a reload settles it. A check embedded in a page that itself loads without
// one isn't recognized, and follows the check host's own rule.

const (
	challengeQueue        = 1024
	challengeVisitCap     = 1000
	challengeVisitKeep    = time.Hour
	challengeProbeRecent  = 20 * time.Second // visits this fresh may be the page being challenged
	challengeProbeMax     = 12
	challengeProbeTimeout = 10 * time.Second
	challengeWait         = 2500 * time.Millisecond // a check connection waits this long for probes
	challengeFollowFor    = 10 * time.Minute        // a challenged site counts this long after its last visit
	challengeHitTTL       = 12 * time.Hour
	challengeMissTTL      = 10 * time.Minute
	challengeFailTTL      = time.Minute
	challengeListKeep     = 24 * time.Hour
	challengeUserAgent    = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// siteVisit is the last time a site was contacted, and how.
type siteVisit struct {
	host  string
	names []string // the binding its rule gave it
	used  string   // the member that carried it, or the direct upstream
	at    time.Time
}

type challengeVerdict struct {
	provider string // "" = answered without a challenge
	failed   bool   // the last probe got no HTTP answer
	exit     string // exit key it was asked through
	at       time.Time
}

type challengeWatch struct {
	d     *handlerDeps // set once wired; nil until then
	now   func() time.Time
	names chan string // direct answers, waiting for run
	// Tests replace these.
	probeFn func(ctx context.Context, host, upstream string) (provider string, err error)
	exitKey func(upstream string) string // "" when the exit IP is unknown
	open    func(host string) bool       // host has a connection open now

	proxied atomic.Bool // a site left through a proxy since start

	mu       sync.Mutex
	visits   map[string]siteVisit
	verdicts map[string]challengeVerdict
	probing  map[string]chan struct{} // closed when the host's probe ends
}

func newChallengeWatch() *challengeWatch {
	w := &challengeWatch{
		now:      time.Now,
		names:    make(chan string, challengeQueue),
		exitKey:  func(string) string { return "" },
		open:     func(string) bool { return false },
		visits:   map[string]siteVisit{},
		verdicts: map[string]challengeVerdict{},
		probing:  map[string]chan struct{}{},
	}
	w.probeFn = w.probe
	return w
}

// Answer implements dnsproxy.AnswerSink: names answered with their real
// address leave without em-wall seeing the connection, so the answer stands
// for the visit. On the DNS path: a non-blocking send, dropped when the
// queue is full.
func (w *challengeWatch) Answer(name string, _ []netip.Addr) {
	if w == nil {
		return
	}
	select {
	case w.names <- name:
	default:
	}
}

func (w *challengeWatch) run(ctx context.Context) {
	if w == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case n := <-w.names:
			w.answered(n)
		}
	}
}

// answered notes a visit for a name that was answered with its real address.
func (w *challengeWatch) answered(name string) {
	if w.d == nil || w.d.engine == nil {
		return
	}
	dec := w.d.engine.Decide(name)
	iface := ""
	switch {
	case dec.Outcome == decision.OutcomeBlock:
		return
	case dec.Outcome == decision.OutcomeRoute && !w.d.calls.directName(name):
		if iface = dec.Interface; proxy.IsProxyInterface(iface) || xray.IsXrayInterface(iface) {
			return // its connection will say which member carried it
		}
	}
	up := directUpstreamFor(iface)
	w.visited(name, 443, []string{up}, up)
}

// visited notes that a connection to host left by used, one of names.
func (w *challengeWatch) visited(host string, port int, names []string, used string) {
	if w == nil || (port != 443 && port != 80) {
		return
	}
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if !strings.Contains(host, ".") || net.ParseIP(host) != nil ||
		strings.HasSuffix(host, ".arpa") || strings.HasSuffix(host, ".local") ||
		challenge.IsChallengeHost(host) {
		return
	}
	if used != directUpstream {
		w.proxied.Store(true)
	}
	now := w.now()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.visits[host] = siteVisit{host: host, names: names, used: used, at: now}
	if len(w.visits) > challengeVisitCap {
		w.pruneLocked(now)
	}
}

// pruneLocked forgets old visits — a challenged site's are kept longer, for
// the list — then the oldest until a quarter of the room is free.
func (w *challengeWatch) pruneLocked(now time.Time) {
	var byAge []siteVisit
	for h, v := range w.visits {
		keep := challengeVisitKeep
		if w.verdicts[h].provider != "" {
			keep = challengeListKeep
		}
		if now.Sub(v.at) >= keep {
			delete(w.visits, h)
			continue
		}
		byAge = append(byAge, v)
	}
	if over := len(byAge) - challengeVisitCap*3/4; over > 0 {
		sort.Slice(byAge, func(i, j int) bool { return byAge[i].at.Before(byAge[j].at) })
		for _, v := range byAge[:over] {
			delete(w.visits, v.host)
		}
	}
	for h := range w.verdicts {
		if _, ok := w.visits[h]; !ok {
			delete(w.verdicts, h)
		}
	}
}

// knownLocked reports whether v's site needs no probe: it is known to
// challenge, or recently answered without a challenge through this exit.
func (w *challengeWatch) knownLocked(v siteVisit, now time.Time) bool {
	vd, ok := w.verdicts[v.host]
	if !ok {
		return false
	}
	age := now.Sub(vd.at)
	switch {
	case vd.failed:
		return age < challengeFailTTL
	case vd.provider != "":
		return age < challengeHitTTL
	}
	return age < challengeMissTTL && vd.exit == w.exitOf(v.used)
}

func (w *challengeWatch) exitOf(upstream string) string {
	if k := w.exitKey(upstream); k != "" {
		return k
	}
	return upstream
}

// latestLocked is the visit whose exit provider's check should leave by.
func (w *challengeWatch) latestLocked(provider string, now time.Time) (siteVisit, bool) {
	var best siteVisit
	for h, vd := range w.verdicts {
		if vd.provider != provider {
			continue
		}
		v, ok := w.visits[h]
		if !ok || !v.at.After(best.at) || (now.Sub(v.at) >= challengeFollowFor && !w.open(h)) {
			continue
		}
		best = v
	}
	return best, best.host != ""
}

// suspectsLocked starts a probe for every recent visit that might be the
// page being challenged and isn't known yet, and returns those visits,
// newest first.
func (w *challengeWatch) suspectsLocked(now time.Time) []siteVisit {
	var out []siteVisit
	for _, v := range w.visits {
		if now.Sub(v.at) < challengeProbeRecent && !w.knownLocked(v, now) {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].at.After(out[j].at) })
	if len(out) > challengeProbeMax {
		out = out[:challengeProbeMax]
	}
	for _, v := range out {
		if w.probing[v.host] == nil {
			done := make(chan struct{})
			w.probing[v.host] = done
			go w.settleVerdict(v, done)
		}
	}
	return out
}

// settleVerdict probes one site and records what it answered.
func (w *challengeWatch) settleVerdict(v siteVisit, done chan struct{}) {
	ctx, cancel := context.WithTimeout(w.bgContext(), challengeProbeTimeout)
	defer cancel()
	provider, err := w.probeFn(ctx, v.host, v.used)
	exit := w.exitOf(v.used)

	w.mu.Lock()
	prev := w.verdicts[v.host]
	vd := challengeVerdict{provider: provider, failed: err != nil, exit: exit, at: w.now()}
	if err != nil {
		vd.provider = prev.provider // no answer says nothing new
	}
	if _, ok := w.visits[v.host]; ok {
		w.verdicts[v.host] = vd
	}
	delete(w.probing, v.host)
	w.mu.Unlock()
	close(done)

	if p, ok := challenge.ByKey(provider); ok && prev.provider != provider {
		log.Printf("em-walld: challenge: %s asks for a bot check (%s) via %s; the check will leave the same way",
			v.host, p.Name, displayUpstream(v.used))
	}
}

func (w *challengeWatch) bgContext() context.Context {
	if w.d != nil {
		return w.d.bgContext()
	}
	return context.Background()
}

// expect is told that a check host was looked up: probing starts now, ahead
// of the connection that will need the answer.
func (w *challengeWatch) expect() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.suspectsLocked(w.now())
}

// exitFor returns the upstreams a connection to check host name must use,
// and the site they come from. ok is false when no visited site is known to
// use this check, and the host's own rule applies. It may wait up to
// challengeWait for a probe of a site visited just now.
func (w *challengeWatch) exitFor(ctx context.Context, name string) (names []string, site string, ok bool) {
	p, isCheck := challenge.ForHost(name)
	if w == nil || !isCheck {
		return nil, "", false
	}
	ctx, cancel := context.WithTimeout(ctx, challengeWait)
	defer cancel()
	for {
		w.mu.Lock()
		now := w.now()
		best, found := w.latestLocked(p.Key, now)
		// A site visited after the best one may be the one being checked.
		var wait chan struct{}
		if ctx.Err() == nil {
			for _, v := range w.suspectsLocked(now) {
				if v.at.After(best.at) {
					wait = w.probing[v.host]
					break
				}
			}
		}
		if wait == nil {
			if found {
				names, site = w.sameExitLocked(best), best.host
			}
			w.mu.Unlock()
			return names, site, found
		}
		w.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
		}
	}
}

// sameExitLocked is the member that carried v, then the members of its
// binding known to leave from the same IP.
func (w *challengeWatch) sameExitLocked(v siteVisit) []string {
	out := []string{v.used}
	k := w.exitKey(v.used)
	if k == "" {
		return out
	}
	for _, n := range v.names {
		if n != v.used && w.exitKey(n) == k {
			out = append(out, n)
		}
	}
	return out
}

// probe asks host for "/" through one upstream and returns the provider
// whose challenge it answered with ("" if none).
func (w *challengeWatch) probe(ctx context.Context, host, upstream string) (string, error) {
	dc, err := w.d.dialThrough(ctx, upstream)
	if err != nil {
		return "", err
	}
	return probeChallenge(ctx, dc, host)
}

// probeChallenge sends one browser-like GET and reads only the headers.
// Redirects aren't followed: the next hop is visited, and noted, on its own.
func probeChallenge(ctx context.Context, dc dialContext, host string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+"/", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", challengeUserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	client := &http.Client{
		// One-shot, like the exit-IP probe: an idle pooled connection
		// would hold a SOCKS stream through xray open indefinitely.
		Transport:     &http.Transport{DialContext: dc, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if p, ok := challenge.Detect(resp.Header); ok {
		return p.Key, nil
	}
	return "", nil
}

// list returns the sites found behind a check in the last day, latest first.
func (w *challengeWatch) list() ipc.ChallengesResult {
	res := ipc.ChallengesResult{Sites: []ipc.ChallengeSiteDTO{}}
	if w == nil || w.d == nil || w.d.engine == nil {
		return res
	}
	res.Active = !w.d.paused()
	if !res.Active {
		return res
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	blocked := map[string][]ipc.ChallengeBlockDTO{} // by provider
	for h, vd := range w.verdicts {
		p, ok := challenge.ByKey(vd.provider)
		v, seen := w.visits[h]
		if !ok || !seen || now.Sub(v.at) >= challengeListKeep || w.d.engine.Decide(h).Outcome == decision.OutcomeBlock {
			continue
		}
		by, done := blocked[p.Key]
		if !done {
			by = []ipc.ChallengeBlockDTO{}
			for _, ch := range p.Hosts {
				if dec := w.d.engine.Decide(ch); dec.Outcome == decision.OutcomeBlock {
					by = append(by, ipc.ChallengeBlockDTO{Host: ch, RuleID: dec.RuleID, RulePattern: dec.Pattern})
				}
			}
			blocked[p.Key] = by
		}
		res.Sites = append(res.Sites, ipc.ChallengeSiteDTO{
			Host: h, Provider: p.Key, ProviderName: p.Name,
			Exit: displayUpstream(v.used), SeenAt: v.at.UTC().Format(time.RFC3339), BlockedBy: by,
		})
	}
	sort.Slice(res.Sites, func(i, j int) bool {
		a, b := res.Sites[i], res.Sites[j]
		if a.SeenAt != b.SeenAt {
			return a.SeenAt > b.SeenAt
		}
		return a.Host < b.Host
	})
	return res
}

// blockedCount is the number of listed sites whose check a rule blocks, for
// the status line.
func (w *challengeWatch) blockedCount() int {
	n := 0
	for _, s := range w.list().Sites {
		if len(s.BlockedBy) > 0 {
			n++
		}
	}
	return n
}

// overrideDecision adjusts a DNS decision where the rules alone don't
// decide (dnsproxy.Config.Override).
func (d *handlerDeps) overrideDecision(name string, dec decision.Decision) decision.Decision {
	_, check := challenge.ForHost(name)
	if check {
		d.challenges.expect()
	}
	if d.routesOff() || dec.Outcome == decision.OutcomeBlock {
		return dec
	}
	if dec.Outcome == decision.OutcomeRoute && d.calls.directName(name) {
		// A call relay going direct: its real address, no FakeIP.
		return decision.Decision{Outcome: decision.OutcomeAllow, RuleID: dec.RuleID, Pattern: dec.Pattern}
	}
	if !check || d.challenges == nil || d.proxyTun == "" || !d.challenges.proxied.Load() {
		return dec
	}
	if dec.Outcome == decision.OutcomeRoute &&
		(proxy.IsProxyInterface(dec.Interface) || xray.IsXrayInterface(dec.Interface)) {
		return dec // already reaches the netstack
	}
	// The rules send this check host out directly (or by an interface).
	// Bring its connections to the netstack, which sends them the way the
	// checked site went, and this way when there is none.
	iface := ""
	if dec.Outcome == decision.OutcomeRoute {
		iface = dec.Interface
	}
	return decision.Decision{Outcome: decision.OutcomeRoute, Interface: proxy.InterfacePrefix + directUpstreamFor(iface),
		RuleID: dec.RuleID, Pattern: dec.Pattern}
}

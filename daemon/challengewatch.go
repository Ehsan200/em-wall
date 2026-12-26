package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ehsan/em-wall/core/challenge"
	"github.com/ehsan/em-wall/core/decision"
	"github.com/ehsan/em-wall/core/ipc"
	"github.com/ehsan/em-wall/core/rules"
)

// The challenge watch finds sites whose bot check can never pass because
// the check and the site leave through different exits.
//
// Cloudflare's managed challenge and AWS WAF's challenge are solved by the
// browser on the provider's own hosts (challenges.cloudflare.com,
// stun.cloudflare.com, *.awswaf.com) and the result is then handed to the
// site. Both tie that result to the client's IP. If a rule sends the site
// through one exit and another rule (or none) sends the challenge hosts
// through a different one, the site rejects every result and the browser
// loops on "Just a moment…". Observed: sandbox.taamir.ae on proxy:v2rayn
// while *.cloudflare.com rode xray:ehsan.
//
// em-wall can't link the two requests at connection time: different names,
// separate TLS sessions, and the challenge page sends
// "referrer-policy: same-origin". So it checks the rules instead:
//
//  1. Every name the DNS proxy answers is noted (saw), off the DNS path.
//  2. Names a non-block rule matches are probed once in a while: an HTTPS
//     GET of "/" through the rule's own exit, headers only, no redirects.
//     A "cf-mitigated: challenge" or "x-amzn-waf-action: challenge"
//     header marks the host as challenged by that provider
//     (challenge.Detect). Only names the user actually visits are probed.
//  3. For each challenged host, the decision engine says which exit its
//     rule uses and which exit each of the provider's challenge hosts
//     uses. A difference is a split (list), and fix edits rules so both
//     sides share one exit.
//
// Splits are computed from the current rules on every read, so a rule
// change shows up at once; only the "does this host challenge" verdicts
// are cached. Observation only, apart from fix, which the user asks for.

const (
	challengeQueue         = 1024
	challengeScanEvery     = 30 * time.Second
	challengeSeenKeep      = 24 * time.Hour // a name unseen this long is forgotten
	challengeSeenCap       = 4000
	challengeProbesPerScan = 6
	challengeProbeTimeout  = 15 * time.Second
	challengeHitTTL        = 12 * time.Hour   // re-probe a challenged host
	challengeMissTTL       = 6 * time.Hour    // re-probe a host that didn't challenge
	challengeFailTTL       = 30 * time.Minute // re-probe after the probe itself failed
	challengeListFresh     = 5 * time.Second  // status polls reuse a recent result
	challengeUserAgent     = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

type challengeVerdict struct {
	provider string // challenge provider key; "" = answered without a challenge
	failed   bool   // the probe got no HTTP answer
	at       time.Time
}

func (v challengeVerdict) due(now time.Time) bool {
	ttl := challengeMissTTL
	switch {
	case v.failed:
		ttl = challengeFailTTL
	case v.provider != "":
		ttl = challengeHitTTL
	}
	return now.Sub(v.at) >= ttl
}

type challengeWatch struct {
	d     *handlerDeps // set once wired; nil until then
	now   func() time.Time
	names chan string
	// probeFn asks host for "/" through iface's exit and reports the
	// challenge provider it answered with. Tests replace it.
	probeFn func(ctx context.Context, host, iface string) (provider string, err error)

	mu       sync.Mutex
	seen     map[string]time.Time
	verdicts map[string]challengeVerdict
	probing  bool
	cached   *ipc.ChallengesResult
	cachedAt time.Time
}

func newChallengeWatch() *challengeWatch {
	w := &challengeWatch{
		now:      time.Now,
		names:    make(chan string, challengeQueue),
		seen:     map[string]time.Time{},
		verdicts: map[string]challengeVerdict{},
	}
	w.probeFn = w.probe
	return w
}

// saw notes a name the DNS proxy answered. On the DNS path: a
// non-blocking send, dropped when the queue is full.
func (w *challengeWatch) saw(name string) {
	if w == nil {
		return
	}
	select {
	case w.names <- name:
	default:
	}
}

// Answer implements dnsproxy.AnswerSink, so forwarded answers (direct
// names, with or without a rule) are seen too. FakeIP answers come
// through storeLogSink.Log instead.
func (w *challengeWatch) Answer(name string, _ []netip.Addr) { w.saw(name) }

func (w *challengeWatch) run(ctx context.Context) {
	if w == nil {
		return
	}
	t := time.NewTicker(challengeScanEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case n := <-w.names:
			w.note(n)
		case <-t.C:
			w.scan(ctx)
		}
	}
}

// note records name as seen now, unless it can't be a website behind a
// challenge.
func (w *challengeWatch) note(name string) {
	name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
	if name == "" || !strings.Contains(name, ".") || net.ParseIP(name) != nil ||
		strings.HasSuffix(name, ".arpa") || strings.HasSuffix(name, ".local") ||
		challenge.IsChallengeHost(name) {
		return
	}
	now := w.now()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.seen[name] = now
	if len(w.seen) > challengeSeenCap {
		w.pruneLocked(now, true)
	}
}

// pruneLocked forgets names unseen for challengeSeenKeep, and their
// verdicts. squeeze also drops the oldest names until the map is back
// under its cap.
func (w *challengeWatch) pruneLocked(now time.Time, squeeze bool) {
	for n, at := range w.seen {
		if now.Sub(at) >= challengeSeenKeep {
			delete(w.seen, n)
		}
	}
	if squeeze && len(w.seen) > challengeSeenCap {
		type aged struct {
			name string
			at   time.Time
		}
		all := make([]aged, 0, len(w.seen))
		for n, at := range w.seen {
			all = append(all, aged{n, at})
		}
		sort.Slice(all, func(i, j int) bool { return all[i].at.Before(all[j].at) })
		for _, a := range all[:len(all)-challengeSeenCap*3/4] {
			delete(w.seen, a.name)
		}
	}
	for n := range w.verdicts {
		if _, ok := w.seen[n]; !ok {
			delete(w.verdicts, n)
		}
	}
}

type challengeProbe struct {
	host, iface string
	seen        time.Time
}

// scan probes the names a non-block rule matches whose verdict is missing
// or old, newest first, a few per round. One batch at a time.
func (w *challengeWatch) scan(ctx context.Context) {
	if w.d == nil || w.d.engine == nil || w.d.routesOff() {
		return
	}
	now := w.now()
	w.mu.Lock()
	w.pruneLocked(now, false)
	if w.probing {
		w.mu.Unlock()
		return
	}
	var due []challengeProbe
	for host, at := range w.seen {
		if v, ok := w.verdicts[host]; ok && !v.due(now) {
			continue
		}
		dec := w.d.engine.Decide(host)
		if dec.RuleID == 0 || dec.Outcome == decision.OutcomeBlock {
			continue
		}
		due = append(due, challengeProbe{host: host, iface: exitOf(dec), seen: at})
	}
	if len(due) == 0 {
		w.mu.Unlock()
		return
	}
	sort.Slice(due, func(i, j int) bool { return due[i].seen.After(due[j].seen) })
	if len(due) > challengeProbesPerScan {
		due = due[:challengeProbesPerScan]
	}
	w.probing = true
	w.mu.Unlock()

	go w.probeBatch(ctx, due)
}

func (w *challengeWatch) probeBatch(ctx context.Context, batch []challengeProbe) {
	defer func() {
		w.mu.Lock()
		w.probing = false
		w.cached = nil
		w.mu.Unlock()
	}()
	for _, p := range batch {
		if ctx.Err() != nil {
			return
		}
		provider, err := w.probeFn(ctx, p.host, p.iface)
		v := challengeVerdict{provider: provider, failed: err != nil, at: w.now()}
		w.mu.Lock()
		prev, had := w.verdicts[p.host]
		w.verdicts[p.host] = v
		w.mu.Unlock()
		if provider != "" && (!had || prev.provider != provider) {
			name := provider
			if pr, ok := challenge.ByKey(provider); ok {
				name = pr.Name
			}
			log.Printf("em-walld: challenge: %s answers with a %s challenge (via %q)", p.host, name, displayExit(p.iface))
		}
	}
}

// probe asks host for "/" through the exit iface names, trying the
// binding's members in the order traffic would, and returns the provider
// of the first answer that is a challenge ("" if it isn't one).
func (w *challengeWatch) probe(ctx context.Context, host, iface string) (string, error) {
	cands, err := w.d.dialCandidatesForInterface(ctx, iface)
	if err != nil {
		return "", err
	}
	var lastErr error
	for _, c := range cands {
		provider, err := probeChallenge(ctx, c.dc, host)
		if err == nil {
			return provider, nil
		}
		lastErr = err
	}
	return "", lastErr
}

// probeChallenge sends one browser-like GET and reads only the headers.
// Redirects aren't followed: the next hop may be another rule's name, and
// it gets probed on its own when the browser visits it.
func probeChallenge(ctx context.Context, dc dialContext, host string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, challengeProbeTimeout)
	defer cancel()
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
		Transport:     &http.Transport{DialContext: dc, DisableKeepAlives: true, TLSHandshakeTimeout: 10 * time.Second},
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

// exitOf is the exit a decision sends a name through, as the engine
// resolved it: the interface for a route, "" (direct) otherwise.
func exitOf(d decision.Decision) string {
	if d.Outcome == decision.OutcomeRoute {
		return d.Interface
	}
	return ""
}

func displayExit(iface string) string {
	if iface == "" {
		return "direct"
	}
	return iface
}

// list returns the current splits.
func (w *challengeWatch) list(ctx context.Context) ipc.ChallengesResult {
	if w == nil {
		return ipc.ChallengesResult{Splits: []ipc.ChallengeSplitDTO{}}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cached != nil && w.now().Sub(w.cachedAt) < challengeListFresh {
		return *w.cached
	}
	res := w.computeLocked(ctx)
	w.cached, w.cachedAt = &res, w.now()
	return res
}

// count is the number of current splits, for the status line.
func (w *challengeWatch) count(ctx context.Context) int {
	if w == nil {
		return 0
	}
	return len(w.list(ctx).Splits)
}

func (w *challengeWatch) computeLocked(ctx context.Context) ipc.ChallengesResult {
	res := ipc.ChallengesResult{Splits: []ipc.ChallengeSplitDTO{}}
	for _, v := range w.verdicts {
		if !v.failed {
			res.Checked++
		}
		if v.provider != "" {
			res.Challenged++
		}
	}
	if w.d == nil || w.d.engine == nil || w.d.store == nil {
		return res
	}
	res.Active = !w.d.routesOff()
	if !res.Active || res.Challenged == 0 {
		return res
	}
	rs, err := w.d.store.List(ctx)
	if err != nil {
		return res
	}
	byID := make(map[int64]rules.Rule, len(rs))
	for _, r := range rs {
		byID[r.ID] = r
	}

	type splitKey struct {
		ruleID   int64
		provider string
	}
	splits := map[splitKey]*ipc.ChallengeSplitDTO{}
	clean := map[splitKey]bool{} // rule+provider pairs already found aligned
	newest := map[splitKey]time.Time{}
	for host, v := range w.verdicts {
		p, ok := challenge.ByKey(v.provider)
		if !ok {
			continue
		}
		dec := w.d.engine.Decide(host)
		if dec.RuleID == 0 || dec.Outcome == decision.OutcomeBlock {
			continue
		}
		k := splitKey{dec.RuleID, p.Key}
		if clean[k] {
			continue
		}
		s := splits[k]
		if s == nil {
			chs := w.misroutedChallengeHosts(p, exitOf(dec), byID)
			if len(chs) == 0 {
				clean[k] = true
				continue
			}
			r := byID[dec.RuleID]
			s = &ipc.ChallengeSplitDTO{
				Provider: p.Key, ProviderName: p.Name,
				RuleID: r.ID, RulePattern: r.Pattern, RuleIface: storedExit(r),
				Challenges: chs,
			}
			splits[k] = s
		}
		s.Hosts = append(s.Hosts, host)
		if v.at.After(newest[k]) {
			newest[k] = v.at
		}
	}
	for k, s := range splits {
		sort.Strings(s.Hosts)
		s.CheckedAt = newest[k].UTC().Format(time.RFC3339)
		res.Splits = append(res.Splits, *s)
	}
	sort.Slice(res.Splits, func(i, j int) bool {
		a, b := res.Splits[i], res.Splits[j]
		if a.RulePattern != b.RulePattern {
			return a.RulePattern < b.RulePattern
		}
		return a.Provider < b.Provider
	})
	return res
}

// misroutedChallengeHosts lists the provider's challenge hosts that don't
// leave by siteExit (an engine-resolved interface, "" = direct).
func (w *challengeWatch) misroutedChallengeHosts(p challenge.Provider, siteExit string, byID map[int64]rules.Rule) []ipc.ChallengeHostDTO {
	var out []ipc.ChallengeHostDTO
	for _, h := range p.Hosts {
		cd := w.d.engine.Decide(h)
		blocked := cd.Outcome == decision.OutcomeBlock
		if !blocked && exitOf(cd) == siteExit {
			continue
		}
		dto := ipc.ChallengeHostDTO{Host: h, RuleID: cd.RuleID, RulePattern: cd.Pattern, Blocked: blocked}
		if r, ok := byID[cd.RuleID]; ok {
			dto.RuleIface = storedExit(r)
		}
		out = append(out, dto)
	}
	return out
}

// storedExit is the exit a rule names, as the user stored it: its
// interface for a route, "" (direct) for an allow. Block rules have none.
func storedExit(r rules.Rule) string {
	if r.Action == rules.ActionRoute {
		return r.Interface
	}
	return ""
}

// fix makes one split's two sides share an exit (ipc.ChallengeFixSite or
// ipc.ChallengeFixChallenge) and returns the rules it changed.
func (w *challengeWatch) fix(ctx context.Context, p ipc.ChallengesFixParams) (ipc.ChallengesFixResult, error) {
	d := w.d
	prov, ok := challenge.ByKey(p.Provider)
	if !ok {
		return ipc.ChallengesFixResult{}, fmt.Errorf("unknown challenge provider %q", p.Provider)
	}
	site, err := d.store.Get(ctx, p.RuleID)
	if err != nil {
		return ipc.ChallengesFixResult{}, err
	}
	if site.Action == rules.ActionBlock {
		return ipc.ChallengesFixResult{}, fmt.Errorf("rule %q blocks its sites; there is nothing to align", site.Pattern)
	}
	ack := exitAckFrom(p.AckExits)

	var changed []rules.Rule
	switch p.Side {
	case ipc.ChallengeFixSite:
		// The site can only follow the challenge hosts if they all leave
		// by one exit; otherwise moving it fixes one host and breaks
		// another. Stored form of the first host's rule, so a set or
		// subscription binding stays a reference.
		var first decision.Decision
		for i, h := range prov.Hosts {
			cd := d.engine.Decide(h)
			if cd.Outcome == decision.OutcomeBlock {
				return ipc.ChallengesFixResult{}, fmt.Errorf("%s is blocked by rule %q: unblock it, or fix the challenge side", h, cd.Pattern)
			}
			if i == 0 {
				first = cd
			} else if exitOf(cd) != exitOf(first) {
				return ipc.ChallengesFixResult{}, fmt.Errorf("%s's challenge hosts leave by different exits (%s via %s, %s via %s): fix the challenge side",
					prov.Name, prov.Hosts[0], displayExit(exitOf(first)), h, displayExit(exitOf(cd)))
			}
		}
		target := ""
		if first.RuleID != 0 {
			cr, err := d.store.Get(ctx, first.RuleID)
			if err != nil {
				return ipc.ChallengesFixResult{}, err
			}
			target = storedExit(cr)
		}
		r, err := w.setRuleExit(ctx, site, target, ack)
		if err != nil {
			return ipc.ChallengesFixResult{}, err
		}
		changed = append(changed, r)

	case ipc.ChallengeFixChallenge:
		target := storedExit(site)
		all, err := d.store.List(ctx)
		if err != nil {
			return ipc.ChallengesFixResult{}, err
		}
		done := map[int64]bool{}
		for _, fp := range prov.FixPatterns {
			// Rules already deciding this pattern's hosts are edited when
			// they sit inside it (challenges.cloudflare.com itself, or
			// *.token.awswaf.com under *.awswaf.com). A broader rule
			// (*.cloudflare.com) is left alone: moving it would move a
			// whole service, so the pattern gets its own rule instead.
			needOwn := false
			for _, h := range prov.Hosts {
				if !challenge.Covers(fp, h) {
					continue
				}
				cd := d.engine.Decide(h)
				if cd.RuleID == 0 || !challenge.Covers(fp, cd.Pattern) {
					needOwn = true
					continue
				}
				if done[cd.RuleID] {
					continue
				}
				done[cd.RuleID] = true
				cr, err := d.store.Get(ctx, cd.RuleID)
				if err != nil {
					return ipc.ChallengesFixResult{}, err
				}
				r, err := w.setRuleExit(ctx, cr, target, ack)
				if err != nil {
					return ipc.ChallengesFixResult{}, err
				}
				changed = append(changed, r)
			}
			if !needOwn {
				continue
			}
			own := rules.Rule{Pattern: fp}
			for _, r := range all {
				if strings.EqualFold(r.Pattern, fp) {
					own = r // e.g. disabled: enabling it is the fix
					break
				}
			}
			if own.ID != 0 && done[own.ID] {
				continue
			}
			r, err := w.setRuleExit(ctx, own, target, ack)
			if err != nil {
				return ipc.ChallengesFixResult{}, err
			}
			done[r.ID] = true
			changed = append(changed, r)
		}

	default:
		return ipc.ChallengesFixResult{}, fmt.Errorf("unknown side %q (want %q or %q)", p.Side, ipc.ChallengeFixSite, ipc.ChallengeFixChallenge)
	}

	_ = d.engine.Reload(ctx)
	d.reconcileIPRoutes(ctx)
	w.mu.Lock()
	w.cached = nil
	w.mu.Unlock()
	res := ipc.ChallengesFixResult{Changed: make([]ipc.RuleDTO, 0, len(changed))}
	for _, r := range changed {
		res.Changed = append(res.Changed, ruleToDTO(r))
		log.Printf("em-walld: challenge fix (%s, %s side): rule %q now %s", prov.Name, p.Side, r.Pattern, displayExit(storedExit(r)))
	}
	return res, nil
}

// setRuleExit points r at exit (stored form, "" = direct), enabled, adding
// it when it has no ID. The caller reloads the engine once at the end.
func (w *challengeWatch) setRuleExit(ctx context.Context, r rules.Rule, exit string, ack exitAck) (rules.Rule, error) {
	d := w.d
	if r.ID != 0 && r.Enabled && storedExit(r) == exit && r.Action != rules.ActionBlock {
		return r, nil // already there
	}
	if r.ID != 0 && storedExit(r) == exit && r.Action == rules.ActionRoute {
		ack = exitAckSkip // binding unchanged, only enabling it
	}
	iface, err := d.validateRuleIface(ctx, exit, ack)
	if err != nil {
		return rules.Rule{}, err
	}
	r.Interface = iface
	r.Action = rules.ActionAllow
	if iface != "" {
		r.Action = rules.ActionRoute
	}
	r.Enabled = true
	if r.ID == 0 {
		return d.store.Add(ctx, r)
	}
	if err := d.store.Update(ctx, r); err != nil {
		return rules.Rule{}, err
	}
	// As MethodRulesUpdate: routes and FakeIP mappings installed for the
	// old binding must not outlive it.
	if d.router != nil {
		_ = d.router.RemoveByRule(ctx, r.ID)
	}
	if d.proxyTable != nil {
		d.proxyTable.RemoveByRule(r.ID)
	}
	return r, nil
}

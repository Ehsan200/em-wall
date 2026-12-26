// Package challenge knows the bot-check services that protect websites
// (Cloudflare's managed challenge, AWS WAF's challenge) well enough to tell
// when a site uses one and which hosts its check runs on.
//
// Why em-wall cares: a challenge is solved by the browser on the
// provider's own hosts (challenges.cloudflare.com, *.awswaf.com) and then
// presented to the site. Both providers tie the result to the client's IP,
// so if the site and the challenge hosts leave through different exits,
// the site never accepts the result and the browser loops on "Just a
// moment…". The daemon uses this package to spot such splits; it never
// solves or bypasses a challenge.
//
// Pure Go: no I/O, no OS calls.
package challenge

import (
	"net/http"
	"strings"
)

// Provider is one bot-check service.
type Provider struct {
	// Key is the stable identifier carried over IPC ("cloudflare").
	Key string
	// Name is shown to the user ("Cloudflare").
	Name string
	// Hosts are names the browser contacts while solving the challenge.
	// The daemon asks the decision engine where each would go; a
	// provider whose hosts are named per customer (AWS WAF's
	// <id>.<region>.token.awswaf.com) lists representative names that the
	// same rules match.
	Hosts []string
	// FixPatterns are the rule patterns that make every challenge host of
	// this provider follow one exit. Each Host is covered by one of them.
	FixPatterns []string
}

// Provider keys.
const (
	Cloudflare = "cloudflare"
	AWSWAF     = "aws-waf"
)

// Providers is every provider the daemon checks for, in display order.
var Providers = []Provider{
	{
		Key:  Cloudflare,
		Name: "Cloudflare",
		// The managed challenge's iframe, and the STUN server its check
		// uses to read the client's address.
		Hosts:       []string{"challenges.cloudflare.com", "stun.cloudflare.com"},
		FixPatterns: []string{"challenges.cloudflare.com", "stun.cloudflare.com"},
	},
	{
		Key:  AWSWAF,
		Name: "AWS WAF",
		// The challenge script and token endpoints live under per-customer
		// names: <id>.<region>.token.awswaf.com, <id>.edge.sdk.awswaf.com,
		// <id>.<region>.captcha.awswaf.com.
		Hosts:       []string{"token.awswaf.com", "edge.sdk.awswaf.com", "captcha.awswaf.com"},
		FixPatterns: []string{"*.awswaf.com"},
	},
}

// ByKey returns the provider with key k.
func ByKey(k string) (Provider, bool) {
	for _, p := range Providers {
		if p.Key == k {
			return p, true
		}
	}
	return Provider{}, false
}

// Detect reports the provider whose challenge a response is, if any. Only
// an actual challenge counts, not a site merely served by the provider:
// most of the web sits behind Cloudflare, and a site that never
// challenges can't be broken by a split.
//
//   - Cloudflare marks a challenge page with "cf-mitigated: challenge".
//   - AWS WAF answers a challenged request with
//     "x-amzn-waf-action: challenge" (or "captcha").
func Detect(h http.Header) (Provider, bool) {
	if strings.EqualFold(strings.TrimSpace(h.Get("Cf-Mitigated")), "challenge") {
		return ByKey(Cloudflare)
	}
	switch strings.ToLower(strings.TrimSpace(h.Get("X-Amzn-Waf-Action"))) {
	case "challenge", "captcha":
		return ByKey(AWSWAF)
	}
	return Provider{}, false
}

// IsChallengeHost reports whether name is one of any provider's challenge
// hosts (covered by a FixPattern). Such names are the challenge, not a
// site behind one.
func IsChallengeHost(name string) bool {
	name = normalize(name)
	for _, p := range Providers {
		for _, fp := range p.FixPatterns {
			if Covers(fp, name) {
				return true
			}
		}
	}
	return false
}

// Covers reports whether every name pattern inner matches is also matched
// by pattern outer, with em-wall's wildcard meaning: "*.x.com" matches
// x.com and every name under it, a pattern without "*." only itself.
// inner may be a plain hostname.
func Covers(outer, inner string) bool {
	outer, inner = normalize(outer), normalize(inner)
	ob, owild := strings.CutPrefix(outer, "*.")
	ib, _ := strings.CutPrefix(inner, "*.")
	if !owild {
		// An exact pattern covers only the same exact pattern.
		return inner == outer
	}
	return ib == ob || strings.HasSuffix(ib, "."+ob)
}

func normalize(s string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
}

package challenge

import (
	"net/http"
	"testing"
)

func TestDetect(t *testing.T) {
	cases := []struct {
		name   string
		header map[string]string
		want   string // provider key, "" = none
	}{
		{"cloudflare challenge", map[string]string{"Cf-Mitigated": "challenge", "Server": "cloudflare"}, Cloudflare},
		{"cloudflare challenge, odd case", map[string]string{"cf-mitigated": " Challenge "}, Cloudflare},
		{"cloudflare without challenge", map[string]string{"Server": "cloudflare", "Cf-Ray": "abc-DFW"}, ""},
		{"aws waf challenge", map[string]string{"X-Amzn-Waf-Action": "challenge"}, AWSWAF},
		{"aws waf captcha", map[string]string{"X-Amzn-Waf-Action": "CAPTCHA"}, AWSWAF},
		{"cloudfront only", map[string]string{"Server": "CloudFront"}, ""},
		{"nothing", nil, ""},
	}
	for _, c := range cases {
		h := http.Header{}
		for k, v := range c.header {
			h.Set(k, v)
		}
		p, ok := Detect(h)
		if got := p.Key; got != c.want || ok != (c.want != "") {
			t.Errorf("%s: Detect = %q, %v; want %q", c.name, got, ok, c.want)
		}
	}
}

func TestCovers(t *testing.T) {
	cases := []struct {
		outer, inner string
		want         bool
	}{
		{"*.awswaf.com", "awswaf.com", true},
		{"*.awswaf.com", "token.awswaf.com", true},
		{"*.awswaf.com", "a.eu-central-1.token.awswaf.com", true},
		{"*.awswaf.com", "*.token.awswaf.com", true},
		{"*.awswaf.com", "*.awswaf.com", true},
		{"*.awswaf.com", "notawswaf.com", false},
		{"*.awswaf.com", "*.com", false},
		{"challenges.cloudflare.com", "challenges.cloudflare.com", true},
		{"challenges.cloudflare.com", "Challenges.Cloudflare.com.", true},
		{"challenges.cloudflare.com", "x.challenges.cloudflare.com", false},
		{"challenges.cloudflare.com", "*.cloudflare.com", false},
		{"*.cloudflare.com", "challenges.cloudflare.com", true},
	}
	for _, c := range cases {
		if got := Covers(c.outer, c.inner); got != c.want {
			t.Errorf("Covers(%q, %q) = %v, want %v", c.outer, c.inner, got, c.want)
		}
	}
}

func TestProvidersAreConsistent(t *testing.T) {
	for _, p := range Providers {
		if got, ok := ByKey(p.Key); !ok || got.Name != p.Name {
			t.Errorf("ByKey(%q) = %+v, %v", p.Key, got, ok)
		}
		for _, h := range p.Hosts {
			covered := false
			for _, fp := range p.FixPatterns {
				covered = covered || Covers(fp, h)
			}
			if !covered {
				t.Errorf("%s: host %q is covered by no fix pattern", p.Key, h)
			}
			if !IsChallengeHost(h) {
				t.Errorf("%s: IsChallengeHost(%q) = false", p.Key, h)
			}
		}
	}
	if IsChallengeHost("sandbox.taamir.ae") || IsChallengeHost("dash.cloudflare.com") {
		t.Error("a site was taken for a challenge host")
	}
}

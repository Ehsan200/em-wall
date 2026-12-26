package groups

import (
	"net"
	"testing"

	"github.com/ehsan/em-wall/core/rules"
)

func TestKnownGroups_HaveExpectedKeys(t *testing.T) {
	want := []string{"anthropic", "openai", "google-ai"}
	have := map[string]bool{}
	for _, g := range KnownGroups() {
		have[g.Key] = true
	}
	for _, w := range want {
		if !have[w] {
			t.Errorf("missing group %q", w)
		}
	}
}

func TestKnownGroups_PatternsLookValid(t *testing.T) {
	for _, g := range KnownGroups() {
		if g.Key == "" || g.DisplayName == "" {
			t.Errorf("group has empty key/name: %+v", g)
		}
		if len(g.Patterns) == 0 {
			t.Errorf("group %q has no patterns", g.Key)
		}
		for _, p := range g.Patterns {
			if p == "" {
				t.Errorf("group %q has an empty pattern", g.Key)
			}
		}
	}
}

func TestKnownGroups_DefaultActionIsValid(t *testing.T) {
	for _, g := range KnownGroups() {
		switch g.DefaultAction {
		case "", "block", "allow":
		default:
			// "route" needs a binding the group can't know.
			t.Errorf("group %q: DefaultAction %q must be empty, block or allow", g.Key, g.DefaultAction)
		}
	}
}

func TestFindByKey(t *testing.T) {
	g := FindByKey("anthropic")
	if g == nil {
		t.Fatal("expected to find anthropic")
	}
	if g.Key != "anthropic" {
		t.Errorf("got %q", g.Key)
	}
	if FindByKey("nonexistent") != nil {
		t.Errorf("expected nil for unknown key")
	}
}

// TestGoogleAI_CoversGeminiBackends locks in the fix for the real-IP leak:
// Gemini/AI Studio call shared Google "-pa" backend hosts (signaler-pa,
// ogads-pa, alkalimakersuite-pa, …) that were not in the group, so they left
// on the default route and Google answered 403. They must now be covered —
// while the rest of Google (Search/Gmail/Drive) must stay OUT of the group so
// enabling it does not route all of Google through the proxy.
func TestGoogleAI_CoversGeminiBackends(t *testing.T) {
	g := FindByKey("google-ai")
	if g == nil {
		t.Fatal("google-ai group missing")
	}
	covered := func(host string) bool {
		for _, p := range g.Patterns {
			if rules.Match(p, host) {
				return true
			}
		}
		return false
	}
	mustCover := []string{
		"signaler-pa.clients6.google.com",         // the reported 403
		"ogads-pa.clients6.google.com",            // the reported 403
		"alkalimakersuite-pa.clients6.google.com", // AI Studio backend
		"gemini.google.com",
		"generativelanguage.googleapis.com",
		"proactivebackend-pa.googleapis.com",
		// Labs / non-google.com product surfaces. Any experiment on
		// withgoogle.com or on the .google TLD must be covered without
		// naming the product.
		"stitch.withgoogle.com",
		"aitestkitchen.withgoogle.com",
		"opal.withgoogle.com",
		"labs.google",
		"jules.google",
		"notebooklm.google",
		"flow.google",
		"opal.google",
		"deepmind.google",
		"illuminate.google.com",
		// Shared app-shell / auth backends they all call.
		"www.gstatic.com",
		"accounts.google.com",
		"oauth2.googleapis.com",
		"identitytoolkit.googleapis.com",
		"aisandbox-pa.googleapis.com",
		// Hosting surfaces the Labs experiments ship on.
		"stitch-prod.appspot.com",
		"opal-labs.web.app",
		"aistudio-x.firebaseapp.com",
		"lh3.usercontent.goog",
	}
	for _, h := range mustCover {
		if !covered(h) {
			t.Errorf("google-ai must cover %q (Gemini backend) but does not", h)
		}
	}
	mustNotCover := []string{
		"www.google.com",   // Search
		"mail.google.com",  // Gmail
		"drive.google.com", // Drive
		"maps.googleapis.com",
	}
	for _, h := range mustNotCover {
		if covered(h) {
			t.Errorf("google-ai must NOT cover %q (would route all of Google)", h)
		}
	}
}

// TestGoogle_CoversAllOfGoogle: the broad "google" group is the opposite of
// google-ai — it MUST cover the mainstream Google products that google-ai
// deliberately excludes.
func TestGoogle_CoversAllOfGoogle(t *testing.T) {
	g := FindByKey("google")
	if g == nil {
		t.Fatal("google group missing")
	}
	covered := func(host string) bool {
		for _, p := range g.Patterns {
			if rules.Match(p, host) {
				return true
			}
		}
		return false
	}
	for _, h := range []string{
		"www.google.com",
		"mail.google.com",
		"drive.google.com",
		"maps.googleapis.com",
		"photos.google.com",
		"accounts.google.com",
		"lh3.googleusercontent.com",
		"fonts.gstatic.com",
		"myapp.appspot.com",
		"myapp.web.app",
		"myapp.firebaseapp.com",
		"myapp-123.cloudfunctions.net",
		"myservice-abc.run.app",
		"lh3.usercontent.goog",
		"blogspot.com",
		"www.waze.com",
	} {
		if !covered(h) {
			t.Errorf("google group must cover %q but does not", h)
		}
	}
}

// TestMicrosoft_CoversVendorSurface: the "microsoft" group is the vendor-wide
// counterpart to "google". The hosts below are the ones that break first when
// only microsoft.com is routed — sign-in (Entra), the M365 workloads on their
// own apexes, and the CDN/asset hosts the apps pull from.
func TestMicrosoft_CoversVendorSurface(t *testing.T) {
	g := FindByKey("microsoft")
	if g == nil {
		t.Fatal("microsoft group missing")
	}
	covered := func(host string) bool {
		for _, p := range g.Patterns {
			if rules.Match(p, host) {
				return true
			}
		}
		return false
	}
	for _, h := range []string{
		// Identity — losing these signs the user out of every product.
		"login.microsoftonline.com",
		"login.live.com",
		"login.windows.net",
		"logincdn.msftauth.net",
		"aadcdn.msauth.net",
		"autologon.microsoftazuread-sso.com",
		"contoso.onmicrosoft.com",
		// M365 workloads.
		"outlook.office365.com",
		"outlook.cloud.microsoft", // the consolidated .microsoft TLD
		"teams.cloud.microsoft",   // ditto
		"res.static.microsoft",    // ditto
		"x.usercontent.microsoft", // ditto
		"contoso.sharepoint.com",
		"admin.onedrive.com",
		"oneclient.sfx.ms",
		"cdn.odc.officeapps.live.com",
		"www.microsoft365.com",
		"graph.microsoft.com",
		"teams.microsoft.com",
		"contoso.mail.protection.outlook.com",
		"x.svc.ms",
		// Azure + Windows.
		"portal.azure.com",
		"contoso.blob.core.windows.net",
		"contoso.azurewebsites.net",
		"download.windowsupdate.com",
		"www.msftconnecttest.com",
		"assets.msn.com",
		"www.bing.com",
		// Other Microsoft-owned brands.
		"www.linkedin.com",
		"static.licdn.com",
		"xsts.auth.xboxlive.com",
		"session.minecraft.net",
		// Stays here: it is under the *.visualstudio.com wildcard that
		// Azure DevOps org URLs also need, so the vscode group claims the
		// exact name instead of taking the wildcard away.
		"code.visualstudio.com",
	} {
		if !covered(h) {
			t.Errorf("microsoft group must cover %q but does not", h)
		}
	}
	// GitHub keeps its own groups; folding it in here would double-create
	// rules for anyone who already applied them.
	for _, h := range []string{
		"github.com",
		"api.githubcopilot.com",
		"www.nuget.org",
		// Moved to the vscode group: leaving them here too would make
		// applying both groups create the same rule twice.
		"main.vscode-cdn.net",
		"gallerycdn.vsassets.io",
		"x.vscode-unpkg.net",
		"insiders.vscode.dev",
	} {
		if covered(h) {
			t.Errorf("microsoft group must NOT cover %q (it has its own group)", h)
		}
	}
}

// TestVSCode_CoversEditorSurface: the editor is only as routable as its
// least-obvious host. Updates and extensions do not come from
// code.visualstudio.com — they come from a PRSS download host and a
// marketplace CDN on entirely different domains, and a group covering only
// the website would leave an extension install hanging.
func TestVSCode_CoversEditorSurface(t *testing.T) {
	g := FindByKey("vscode")
	if g == nil {
		t.Fatal("vscode group missing")
	}
	covered := func(host string) bool {
		for _, p := range g.Patterns {
			if rules.Match(p, host) {
				return true
			}
		}
		return false
	}
	for _, h := range []string{
		"code.visualstudio.com",
		"update.code.visualstudio.com",
		"vscode.download.prss.microsoft.com", // update + extension payloads
		"marketplace.visualstudio.com",
		"gallery.vsassets.io",
		"gallerycdn.vsassets.io",
		"main.vscode-cdn.net",
		"vscode.dev",
		"insiders.vscode.dev",
		"x.vscode-unpkg.net",
		"download.visualstudio.microsoft.com", // C/C++ and C# extension payloads
		"vscode-sync.trafficmanager.net",
		"vscode-sync-insiders.trafficmanager.net",
		"default.exp-tas.com",
		"global.rel.tunnels.api.visualstudio.com",
		"v3-euw.cluster.rel.tunnels.api.visualstudio.com", // regional cluster
		"x.devtunnels.ms",
		"vsmarketplacebadges.dev",
	} {
		if !covered(h) {
			t.Errorf("vscode group must cover %q but does not", h)
		}
	}
	// The PRSS pin must stay a pin: taking *.prss.microsoft.com would drag
	// in every other Microsoft product's downloads.
	for _, h := range []string{
		"officecdn.download.prss.microsoft.com",
		"api.githubcopilot.com",
	} {
		if covered(h) {
			t.Errorf("vscode group must NOT cover %q", h)
		}
	}
}

// TestVSCode_WinsAttributionOverMicrosoft: GroupForKey returns the first
// group that claims a host, so the vscode entry has to sit ahead of the
// microsoft one in KnownGroups. If it ever moves below it, every VS Code
// host silently reappears on the dashboard as "Microsoft (all)".
func TestVSCode_WinsAttributionOverMicrosoft(t *testing.T) {
	for _, h := range []string{
		"code.visualstudio.com",
		"vscode.download.prss.microsoft.com",
		"marketplace.visualstudio.com",
		"vscode.blob.core.windows.net",
		"az764295.vo.msecnd.net",
		"vscode-redirect.azurewebsites.net",
	} {
		key, _, ok := GroupForKey(h)
		if !ok {
			t.Errorf("%q is claimed by no group", h)
			continue
		}
		if key != "vscode" {
			t.Errorf("%q attributed to %q, want \"vscode\"", h, key)
		}
	}
}

// TestCategories_CoverEveryGroup: an unlabelled group silently falls into
// "Other" in the UI's quick-add sections, which is how a new group ends up
// filed away from its siblings. Every curated key must be in the table, and
// every category must be one the UI knows how to order.
func TestCategories_CoverEveryGroup(t *testing.T) {
	known := map[string]bool{}
	for _, c := range CategoryOrder() {
		known[c] = true
	}
	for _, g := range KnownGroups() {
		c, ok := categories[g.Key]
		if !ok {
			t.Errorf("group %q has no category — add it to core/groups/category.go", g.Key)
			continue
		}
		if !known[c] {
			t.Errorf("group %q has category %q which is not in CategoryOrder()", g.Key, c)
		}
	}
}

// TestDevRegistries_CoverRealFetchHosts: a package manager is useless if the
// registry host is routed but the artifact CDN it redirects to is not (pip →
// files.pythonhosted.org, go → proxy/sum, npm → registry.npmjs.org). Also locks
// the ordering choice that "maven" — not "android-studio" — owns Maven Central.
func TestDevRegistries_CoverRealFetchHosts(t *testing.T) {
	covers := func(key, host string) bool {
		g := FindByKey(key)
		if g == nil {
			t.Fatalf("group %q missing", key)
		}
		for _, p := range g.Patterns {
			if rules.Match(p, host) {
				return true
			}
		}
		return false
	}
	for _, c := range []struct{ key, host string }{
		{"python", "pypi.org"},
		{"python", "files.pythonhosted.org"},
		{"python", "www.python.org"},
		{"golang", "proxy.golang.org"},
		{"golang", "sum.golang.org"},
		{"golang", "pkg.go.dev"},
		{"maven", "repo1.maven.org"},
		{"maven", "repo.maven.apache.org"},
		{"maven", "plugins.gradle.org"},
		{"maven", "oss.sonatype.org"},
		{"npm", "registry.npmjs.org"},
		{"npm", "nodejs.org"},
		{"rust", "static.crates.io"},
		{"rust", "index.crates.io"},
		{"rust", "static.rust-lang.org"},
		{"ruby", "rubygems.org"},
		{"dotnet", "api.nuget.org"},
		{"php", "repo.packagist.org"},
		{"hashicorp", "releases.hashicorp.com"},
		{"hashicorp", "registry.terraform.io"},
		{"kubernetes", "registry.k8s.io"},
		{"kubernetes", "dl.k8s.io"},
		{"kubernetes", "cdn.dl.k8s.io"},
		{"kubernetes", "pkgs.k8s.io"},
		{"kubernetes", "us-west1-docker.pkg.dev"},
		{"kubernetes", "get.k3s.io"},
		{"kubernetes", "update.k3s.io"},
		{"kubernetes", "get.helm.sh"},
		{"kubernetes", "quay.io"},
		{"kubernetes", "cdn01.quay.io"},
	} {
		if !covers(c.key, c.host) {
			t.Errorf("group %q must cover %q but does not", c.key, c.host)
		}
	}
	// Attribution: the JVM hosts belong to "maven", which is listed before
	// "android-studio" so GroupForKey resolves them there.
	if k, _, ok := GroupForKey("repo1.maven.org"); !ok || k != "maven" {
		t.Errorf("repo1.maven.org attributed to %q (ok=%v), want \"maven\"", k, ok)
	}
}

// TestConsumerBrands_CoverCDNHosts: each of these services serves its real
// payload from a domain that is not the brand domain — Airbnb photos from
// muscache.com (CNAMEd into airbnb.net), Booking photos/bundles from
// bstatic.com, Pandora audio/art from p-cdn.com — so a group holding only
// the brand domain routes the page but not its content.
func TestConsumerBrands_CoverCDNHosts(t *testing.T) {
	covers := func(key, host string) bool {
		g := FindByKey(key)
		if g == nil {
			t.Fatalf("group %q missing", key)
		}
		for _, p := range g.Patterns {
			if rules.Match(p, host) {
				return true
			}
		}
		return false
	}
	for _, c := range []struct{ key, host string }{
		{"airbnb", "www.airbnb.com"},
		{"airbnb", "a0.muscache.com"},
		{"airbnb", "muscache.production.global.product.origins.airbnb.net"},
		{"airbnb", "www.airbnb.co.uk"},
		{"airbnb", "abnb.me"},
		{"pandora", "www.pandora.com"},
		{"pandora", "cont-1.p-cdn.com"},
		{"pandora", "mediaserver-cont-dc6-1-v4v6.pandora.com"},
		{"pandora", "pdora.co"},
		{"booking", "www.booking.com"},
		{"booking", "cf.bstatic.com"},
		{"booking", "q-xx.bstatic.com"},
		{"medium", "medium.com"},
		{"medium", "miro.medium.com"},
	} {
		if !covers(c.key, c.host) {
			t.Errorf("group %q must cover %q but does not", c.key, c.host)
		}
	}
}

// TestApple_CoversVendorSurface: Apple fans most of its traffic out through
// domains that are not apple.com — artwork from mzstatic, iCloud payload from
// icloud-content, the edge from cdn-apple/aaplimg, and nearly every name
// CNAMEs into apple-dns.net — so a group holding only *.apple.com routes the
// sign-in but not the content.
func TestApple_CoversVendorSurface(t *testing.T) {
	g := FindByKey("apple")
	if g == nil {
		t.Fatal("apple group missing")
	}
	covered := func(host string) bool {
		for _, p := range g.Patterns {
			if rules.Match(p, host) {
				return true
			}
		}
		return false
	}
	for _, h := range []string{
		// Identity + store.
		"appleid.apple.com",
		"idmsa.apple.com",
		"buy.itunes.apple.com",
		"apps.apple.com",
		"init.itunes.apple.com",
		// iCloud.
		"www.icloud.com",
		"p123-content.icloud.com",
		"cvws.icloud-content.com",
		"api.apple-cloudkit.com",
		"imap.mail.me.com",
		// Media, maps, updates, push.
		"music.apple.com",
		"is1-ssl.mzstatic.com",
		"gsp-ssl.ls.apple.com",
		"swscan.apple.com",
		"gateway.push.apple.com",
		"cdn.apple-mapkit.com",
		"play.itunes.apple.com",
		// Edge / steering.
		"cdn.cdn-apple.com",
		"iphone-ld.origin-apple.com.akadns.net.aaplimg.com",
		"www.apple.com.edgekey.net.apple-dns.net",
		"captive.apple.com",
		"www.appleiphonecell.com",
		// Apple-owned brands.
		"www.shazam.com",
		"www.beatsbydre.com",
	} {
		if !covered(h) {
			t.Errorf("apple group must cover %q but does not", h)
		}
	}
}

// TestSony_CoversPSNSurface: PlayStation splits its surface across two
// apexes — the storefront/web on playstation.com and the whole PSN backend
// (auth, downloads, community) on playstation.net — so covering only the
// first signs the console out of everything.
func TestSony_CoversPSNSurface(t *testing.T) {
	g := FindByKey("sony")
	if g == nil {
		t.Fatal("sony group missing")
	}
	covered := func(host string) bool {
		for _, p := range g.Patterns {
			if rules.Match(p, host) {
				return true
			}
		}
		return false
	}
	for _, h := range []string{
		"www.playstation.com",
		"store.playstation.com",
		"image.api.playstation.com",
		"auth.api.sonyentertainmentnetwork.com",
		"ca.account.sony.com",
		"gst.prod.dl.playstation.net",
		"np.community.playstation.net",
		"us-prof.np.community.playstation.net",
		"www.sonyinteractive.com",
		"www.sony.co.jp",
		"www.sonymusic.com",
		"www.sonypictures.com",
		"www.crunchyroll.com",
	} {
		if !covered(h) {
			t.Errorf("sony group must cover %q but does not", h)
		}
	}
}

// TestGrok_CoversUserContentAndXSurface locks in the login-via-X gap: Grok
// serves user content from grokusercontent.com and is reachable as grok.x.com
// during "sign in with X", neither covered by the original three patterns.
func TestGrok_CoversUserContentAndXSurface(t *testing.T) {
	g := FindByKey("grok")
	if g == nil {
		t.Fatal("grok group missing")
	}
	covered := func(host string) bool {
		for _, p := range g.Patterns {
			if rules.Match(p, host) {
				return true
			}
		}
		return false
	}
	for _, h := range []string{
		"grokusercontent.com",
		"assets.grokusercontent.com",
		"grok.x.com",
		"api.x.ai",
	} {
		if !covered(h) {
			t.Errorf("grok group must cover %q but does not", h)
		}
	}
}

// Kimi is served from two brands (kimi.com/.ai and Moonshot's moonshot.cn/.ai):
// chat, the CN + international API/platform, and the static/file/image CDNs.
func TestKimi_CoversChatAPIAndCDN(t *testing.T) {
	g := FindByKey("kimi")
	if g == nil {
		t.Fatal("kimi group missing")
	}
	covered := func(host string) bool {
		for _, p := range g.Patterns {
			if rules.Match(p, host) {
				return true
			}
		}
		return false
	}
	for _, h := range []string{
		"kimi.com",
		"www.kimi.com",
		"kimi.ai",
		"kimi.moonshot.cn",
		"api.moonshot.ai",
		"api.moonshot.cn",
		"api.kimi.com",
		"platform.moonshot.ai",
		"platform.kimi.ai",
		"statics.moonshot.cn",
		"statics.kimi.ai",
		"kimi-file.moonshot.cn",
		"kimi-img.moonshot.cn",
		"kimi-web-img.moonshot.cn",
	} {
		if !covered(h) {
			t.Errorf("kimi group must cover %q but does not", h)
		}
	}
}

// The webrtc group must catch the STUN/TURN servers common ICE configs name,
// and must NOT swallow the rest of the shared zones they live in — routing
// every *.l.google.com or *.microsoft.com host through a proxy is not what
// applying "WebRTC" means.
func TestWebRTC_CoversStunTurnOnly(t *testing.T) {
	g := FindByKey("webrtc")
	if g == nil {
		t.Fatal("webrtc group missing")
	}
	covered := func(host string) bool {
		for _, p := range g.Patterns {
			if rules.Match(p, host) {
				return true
			}
		}
		return false
	}
	for _, h := range []string{
		"stun.l.google.com",
		"stun4.l.google.com",
		"global.stun.twilio.com",
		"global.turn.twilio.com",
		"stun.cloudflare.com",
		"turn.cloudflare.com",
		"worldaz.relay.teams.microsoft.com",
		"myproject.turn.livekit.cloud",
		"meet-jit-si-turnrelay.jitsi.net",
		"standard.relay.metered.ca",
		"global.xirsys.com",
	} {
		if !covered(h) {
			t.Errorf("webrtc group must cover %q but does not", h)
		}
	}
	for _, h := range []string{
		"www3.l.google.com",
		"googlehosted.l.google.com",
		"teams.microsoft.com",
		"twilio.com",
		"www.cloudflare.com",
		"livekit.cloud",
	} {
		if covered(h) {
			t.Errorf("webrtc group must not cover %q", h)
		}
	}
}

// The anthropic group must cover Claude web, Desktop, Code, MCP widgets,
// Anthropic's dedicated Sentry ingest, and both published inbound IPv4 CIDRs,
// while NOT swallowing generic Sentry/Datadog/Statsig hosts that belong in
// telemetry-common.
func TestAnthropic_CoversDesktopMCPAndInboundCIDRs(t *testing.T) {
	g := FindByKey("anthropic")
	if g == nil {
		t.Fatal("anthropic group missing")
	}
	covered := func(key string) bool {
		for _, p := range g.Patterns {
			if rules.MatchKey(p, key) {
				return true
			}
		}
		return false
	}
	for _, k := range []string{
		"api.anthropic.com",
		"claude.ai",
		"downloads.claude.ai",
		"platform.claude.com",
		"sso.claude.com",
		"bridge.claudeusercontent.com",
		"app.claudemcpclient.com",
		"widget.claudemcpcontent.com",
		"demo.claude.site",
		"claude.app",
		"o1158394.ingest.us.sentry.io",
		"160.79.104.10",
		"153.61.224.10",
	} {
		if !covered(k) {
			t.Errorf("anthropic group must cover %q but does not", k)
		}
	}
	for _, k := range []string{
		"o999999.ingest.us.sentry.io",
		"sentry.io",
		"api.statsigapi.net",
		"http-intake.logs.us5.datadoghq.com",
	} {
		if covered(k) {
			t.Errorf("anthropic group must not cover shared telemetry host %q", k)
		}
	}
}

// teams-media must cover Teams' media relays (both naming schemes) and
// Microsoft's published Teams media ranges, be applied as direct by
// default, and win attribution over webrtc and microsoft for relay traffic,
// while leaving Teams' signaling and app hosts to the microsoft group.
func TestTeamsMedia_CoversRelaysAndMediaRanges(t *testing.T) {
	g := FindByKey("teams-media")
	if g == nil {
		t.Fatal("teams-media group missing")
	}
	if g.DefaultAction != "allow" {
		t.Errorf("teams-media exists to be applied as direct, DefaultAction = %q", g.DefaultAction)
	}
	covered := func(key string) bool {
		for _, p := range g.Patterns {
			if rules.MatchKey(p, key) {
				return true
			}
		}
		return false
	}
	for _, k := range []string{
		"worldaz.relay.teams.microsoft.com",
		"gateway-world.az.relay.teams.cloud.microsoft",
		"52.112.0.1",
		"52.115.255.254",
		"52.122.0.1",
		"52.123.255.254",
	} {
		if !covered(k) {
			t.Errorf("teams-media must cover %q", k)
		}
		if gk, _, _ := GroupForKey(k); gk != "teams-media" {
			t.Errorf("%s must be attributed to teams-media, got %q", k, gk)
		}
	}
	for _, k := range []string{
		"teams.microsoft.com",
		"config.teams.microsoft.com",
		"teams.cloud.microsoft",
		"go.trouter.teams.microsoft.com",
		"52.111.255.254",
		"52.116.0.1",
		"52.124.0.1",
	} {
		if covered(k) {
			t.Errorf("teams-media must not cover %q", k)
		}
	}
	for _, p := range g.Patterns {
		if ip, _, err := net.ParseCIDR(p); err == nil && ip.To4() == nil {
			t.Errorf("teams-media is IPv4 only, got %s", p)
		}
	}
}

// Package groups holds predefined collections of domain patterns for
// well-known services. Used by the UI to one-click create N rules
// covering an entire service ("Claude / Anthropic", "OpenAI", …)
// instead of typing each pattern manually.
//
// Patterns use the same wildcard semantics as the rule engine
// (rules.Match): `*.x.com` matches the apex `x.com` and any
// subdomain. So we only need one entry per top-level domain.
package groups

type Group struct {
	Key         string   `json:"key"`
	DisplayName string   `json:"displayName"`
	Description string   `json:"description"`
	Patterns    []string `json:"patterns"`
	Icon        string   `json:"icon"` // inline SVG
	// Dynamic, when set, means Patterns is only a seed: the live list is
	// fetched from the vendor's published feed and cached by the daemon.
	// See dynamic.go.
	Dynamic *DynamicSource `json:"dynamic,omitempty"`
	// DefaultAction preselects the action in the UI's apply form; "" means
	// the form's own default (block). "allow" (shown as direct) is for
	// groups that exist as exceptions inside a broader routed group.
	DefaultAction string `json:"defaultAction,omitempty"`
}

// KnownGroups returns the curated registry. Order is the recommended
// display order in the UI.
func KnownGroups() []Group {
	return []Group{
		{
			Key:         "anthropic",
			DisplayName: "Claude / Anthropic",
			Description: "Claude (web, desktop, Code), Anthropic API, Console, Workbench, artifact & MCP sandboxes",
			Patterns: []string{
				"*.anthropic.com",
				"*.claude.ai",
				"*.claude.com",
				"*.claudeusercontent.com", // artifact iframe sandbox
				"*.claudemcpclient.com",   // MCP client / Desktop connectors
				"*.claudemcpcontent.com",  // MCP interactive app widgets
				"*.claude.site",           // published artifacts
				"*.claude.app",
				"*.claude.dev",
				"*.claude.new",
				"*.clau.de",
				// Anthropic's dedicated Sentry project ingest host (exact host,
				// not *.sentry.io — leaves other apps' Sentry in telemetry-common).
				"o1158394.ingest.us.sentry.io",
				"challenges.cloudflare.com",
				// Anthropic's published inbound IPv4 ranges (docs.claude.com/en/api/
				// ip-addresses). Catches anything that dials Anthropic by IP or
				// via a hostname this group doesn't list. IPv4 only — v6 egress
				// via the proxy utun isn't guaranteed, so 2607:6bc0::/48 is out.
				"160.79.104.0/23",
				"153.61.224.0/22",
			},
			Icon: svgBranded("A", "#d97757", "#fef2e8", "#ffffff"),
		},
		{
			Key:         "openai",
			DisplayName: "OpenAI / ChatGPT / Codex",
			Description: "ChatGPT, OpenAI API, Codex, platform, Sora, DALL·E",
			Patterns: []string{
				"*.openai.com",
				// Codex CLI's second first-party domain: Agent Identity
				// (auth.api.openai.org/api/accounts) and the remote
				// exec-server, whose API-key auth it explicitly allows on
				// "openai.com and openai.org hosts and subdomains".
				"*.openai.org",
				"*.chatgpt.com",
				// Non-prod ChatGPT env Codex accepts as a backend
				// (chatgpt-staging.com/backend-api, /codex).
				"*.chatgpt-staging.com",
				"*.oaistatic.com",
				"*.oaiusercontent.com",
				"*.sora.com",
				"*.openai.azure.com",
				"*.ai.com",
				"*.chatgpt.livekit.cloud",
			},
			Icon: svgOpenAI(),
		},
		{
			Key:         "google-ai",
			DisplayName: "Google AI",
			Description: "Gemini, NotebookLM, AI Studio, AntiGravity, every Google Labs experiment + the shared Google backends they call",
			Patterns: []string{
				// Product front-ends.
				"*.gemini.google.com",
				"*.notebooklm.google.com",
				"*.aistudio.google.com",
				"*.makersuite.google.com", // legacy AI Studio host, still redirected to
				"*.bard.google.com",
				"*.googleai.com",
				"*.ai.google.dev",
				"*.antigravity.app",
				"*.antigravity.com",
				"*.clients6.google.com",
				"*.generativelanguage.googleapis.com",
				"proactivebackend-pa.googleapis.com",
				"apis.google.com",
				"ogs.google.com",
				"*.googleusercontent.com",
				// Google ships its AI products on two surfaces that are not
				// under google.com, so none of the patterns above reach them:
				//   withgoogle.com — every Labs/experiment front-end
				//   the .google TLD — Google's own TLD, so a bare wildcard is
				//     safe here and covers each new product without a code
				//     change. Lowest specificity of any pattern in the group,
				//     so a hand-written rule always outranks it.
				"*.withgoogle.com",
				"*.google",
				// Labs tools that kept a google.com host instead.
				"illuminate.google.com",
				// Shared backends every one of these web apps needs. Without
				// them the front-end is proxied but its app shell, sign-in or
				// API calls are not, so the page half-loads or login loops.
				"accounts.google.com",            // sign-in / OAuth consent
				"oauth2.googleapis.com",          // token exchange + refresh
				"identitytoolkit.googleapis.com", // Firebase auth (Labs apps)
				"securetoken.googleapis.com",     // Firebase token refresh
				"waa-pa.googleapis.com",          // abuse/attestation gate
				"aisandbox-pa.googleapis.com",    // Labs model backend
				"*.gstatic.com",                  // app-shell JS/CSS/fonts
				"fonts.googleapis.com",
				// Google's own hosting surfaces. Labs experiments and the
				// AI product front-ends are served off App Engine / Firebase
				// Hosting, and Gemini/AI Studio serve uploads + generated
				// media from usercontent.goog. These are shared GCP hosting
				// domains, so enabling this group also routes third parties
				// that happen to sit on them — accepted: without them the
				// experiments load half their assets off the default route.
				"*.appspot.com",
				"*.web.app",
				"*.firebaseapp.com",
				"*.usercontent.goog",
			},
			Icon: svgBranded("G", "#4285f4", "#34a853", "#ffffff"),
		},
		{
			Key:         "google",
			DisplayName: "Google (all)",
			Description: "Search, Gmail, Drive/Docs, Maps, Photos, Accounts, Play + Google shared CDNs/APIs. Routes ALL of Google — broader than Google AI.",
			Patterns: []string{
				// Product front-ends + accounts (apex + every subdomain).
				"*.google.com",
				"*.gmail.com",
				"*.googlemail.com",
				// Shared backends / CDNs the products call.
				"*.googleapis.com",
				"*.gstatic.com",
				"*.googleusercontent.com",
				"*.ggpht.com",
				"*.gvt1.com",
				"*.gvt2.com",
				"*.gvt3.com",
				"*.goog",   // pki.goog, *.gke.goog
				"*.google", // Google's own TLD: blog.google, jules.google, …
				"*.googlesource.com",
				"*.recaptcha.net",
				"*.usercontent.goog", // Gemini/AI Studio uploads + generated media
				// Google-run hosting: App Engine, Firebase Hosting, Cloud
				// Functions, Cloud Run. Shared with GCP customers, so this
				// pulls some third-party apps in too — the price of covering
				// every Google product that ships on them.
				"*.appspot.com",
				"*.web.app",
				"*.firebaseapp.com",
				"*.firebaseio.com",
				"*.firebasestorage.app",
				"*.cloudfunctions.net",
				"*.run.app",
				"*.firebase.com",
				"*.firebase.google.com", // redundant with *.google.com, kept explicit
				// Shorteners / brand domains.
				"*.withgoogle.com",
				"*.goo.gl",
				"*.g.co",
				"*.abc.xyz", // Alphabet
				// Other Google-owned properties that are not under google.com.
				"*.blogger.com",
				"*.blogspot.com",
				"*.android.com",
				"*.chromium.org",
				"*.waze.com",
				"*.fitbit.com",
				"*.nest.com",
				"*.googledomains.com",
				"*.gmodules.com",
				// Analytics / tag / ads (Google-owned).
				"*.google-analytics.com",
				"*.googletagmanager.com",
				"*.googletagservices.com",
				"*.googlesyndication.com",
				"*.googleadservices.com",
				"*.doubleclick.net",
				"*.2mdn.net",
				"*.admob.com",
			},
			Icon: svgGoogle(),
		},
		{
			Key:         "google-meet",
			DisplayName: "Google Meet media (direct)",
			Description: "The address ranges Google publishes for Meet's audio and video servers. Apply it as direct: the call's media then leaves on your own connection over UDP, while joining, sign-in and the Meet page stay on whatever routes Google. Media sent through a proxy that can't carry UDP falls back to TCP inside the tunnel, which is what makes calls lag and freeze. Fixed list: Google has no feed for it, so the Health tab warns when Meet media goes to an address outside it.",
			// support.google.com/a/answer/1279090 ("Meet media IP ranges").
			// Before google-media in this list so usage attribution credits
			// these addresses to Meet, not to Google at large. IPv4 only:
			// google-media is IPv4 only, so Meet's IPv6 media
			// (2001:4860:4864:4:8000::/128, 2001:4860:4864:5::/64,
			// 2001:4860:4864:6::/64) never reaches the proxy to begin with.
			Patterns:      GoogleMeetMediaRanges,
			DefaultAction: "allow",
			Icon:          svgBranded("M", "#00ac47", "#ffffff", "#ffffff"),
		},
		{
			Key:         "teams-media",
			DisplayName: "Microsoft Teams media (direct)",
			Description: "Teams' audio and video: the media relays by name and the address ranges Microsoft publishes for Teams media. Apply it as direct: the call's media then leaves on your own connection over UDP, while sign-in, chat and the Teams app stay on whatever routes Microsoft. Media sent through a proxy that can't carry UDP falls back to TCP inside the tunnel, which is what makes calls lag and freeze. The Health tab warns when Teams media still goes through a proxy.",
			// learn.microsoft.com/microsoft-365/enterprise/urls-and-ip-address-ranges
			// (ID 11, "Optimize": UDP 3478-3481 to these ranges). The relays
			// are named in the call setup and resolved through DNS, so the
			// names are what decide the route; the ranges cover media to raw
			// addresses from the SDP. Before webrtc and microsoft in this list
			// so usage attribution credits relay traffic to Teams. IPv4 only,
			// like google-meet: 2603:1063::/38 is left out.
			Patterns:      append(append([]string{}, TeamsRelayPatterns...), TeamsMediaRanges...),
			DefaultAction: "allow",
			Icon:          svgBranded("T", "#5059c9", "#ffffff", "#ffffff"),
		},
		{
			Key:         "google-media",
			DisplayName: "Google Media (Meet / WebRTC)",
			Description: "Google Meet, WebRTC and QUIC media endpoints. These are dialed by raw IP straight out of the SDP — no DNS query is ever made for them, so the domain patterns in the Google groups cannot catch them. Auto-refreshed from Google's published range list.",
			// Seed = Google's long-standing service netblocks (the Meet media
			// ranges Workspace documents are inside these). Replaced wholesale
			// by the live feed on the first successful refresh. IPv4 only:
			// v6 egress via the proxy utun isn't guaranteed, same as Telegram.
			Patterns: []string{
				"64.233.160.0/19",
				"66.102.0.0/20",
				"66.249.80.0/20",
				"72.14.192.0/18",
				"74.125.0.0/16",
				"108.177.0.0/17",
				"142.250.0.0/15",
				"172.217.0.0/16",
				"172.253.0.0/16",
				"173.194.0.0/16",
				"209.85.128.0/17",
				"216.58.192.0/19",
				"216.239.32.0/19",
			},
			Dynamic: &DynamicSource{
				URL: "https://www.gstatic.com/ipranges/goog.json",
				// Subtract the GCP-customer ranges: goog.json is a superset
				// that includes them, and routing every GCP-hosted third
				// party through the proxy is not what this group is for.
				ExcludeURL: "https://www.gstatic.com/ipranges/cloud.json",
				Format:     FormatGoogleIPRanges,
				IPv4Only:   true,
				// Google Public DNS. The daemon may be forwarding to 8.8.8.8;
				// pinning that through the proxy utun would put every upstream
				// lookup behind the proxy's availability.
				Exclude: []string{"8.8.8.0/24", "8.8.4.0/24"},
			},
			Icon: svgGoogleMeet(),
		},
		{
			Key:         "webrtc",
			DisplayName: "WebRTC STUN / TURN",
			Description: "Public STUN and TURN servers browsers and call apps use to find your public IP and relay media. Route it through a proxy so the IP a call reveals is the exit's, not yours. Needs a UDP-capable upstream (xray or SOCKS5). Peer-to-peer media to raw IPs still goes direct.",
			// Hostnames only: STUN/TURN servers are named in the app's ICE
			// config and resolved through DNS, so a route rule FakeIPs them
			// and the UDP binding/allocation rides the proxy's UDP relay.
			// Exact names where the parent zone is shared with unrelated
			// traffic (l.google.com fronts far more than STUN).
			Patterns: []string{
				// Google — the default STUN server in most WebRTC samples.
				"stun.l.google.com",
				"stun1.l.google.com",
				"stun2.l.google.com",
				"stun3.l.google.com",
				"stun4.l.google.com",
				// Mozilla (Firefox Hello legacy, still in many configs).
				"stun.services.mozilla.com",
				// Twilio Network Traversal Service.
				"*.stun.twilio.com",
				"*.turn.twilio.com",
				// Cloudflare Realtime / Calls.
				"stun.cloudflare.com",
				"turn.cloudflare.com",
				// Microsoft Teams media relays.
				"*.relay.teams.microsoft.com",
				// LiveKit Cloud TURN (ChatGPT voice, many SaaS call apps).
				"*.turn.livekit.cloud",
				// Jitsi Meet public instance.
				"meet-jit-si-turnrelay.jitsi.net",
				// Hosted STUN/TURN providers.
				"*.relay.metered.ca",
				"*.xirsys.com",
				"stun.stunprotocol.org",
			},
			Icon: svgWebRTC(),
		},
		{
			Key:         "github-copilot",
			DisplayName: "GitHub Copilot",
			Description: "Copilot Chat + suggestion endpoints",
			Patterns: []string{
				"*.githubcopilot.com",
				"*.individual.githubcopilot.com",
				"*.business.githubcopilot.com",
				"*.copilot.github.com",
			},
			Icon: svgCopilot(),
		},
		{
			Key:         "cursor",
			DisplayName: "Cursor",
			Description: "Cursor AI editor endpoints",
			Patterns: []string{
				"*.cursor.sh",
				"*.cursor.com",
				"*.cursor.so",
				"*.cursorapi.com",
				"*.cursor-cdn.com",
			},
			Icon: svgBranded("C", "#000000", "#cccccc", "#ffffff"),
		},
		{
			Key:         "perplexity",
			DisplayName: "Perplexity",
			Description: "Perplexity.ai search",
			Patterns: []string{
				"*.perplexity.ai",
				"*.pplx.ai",
			},
			Icon: svgBranded("P", "#22b8cd", "#0a4f5e", "#ffffff"),
		},
		{
			Key:         "huggingface",
			DisplayName: "Hugging Face",
			Description: "Hugging Face hub, inference, datasets",
			Patterns: []string{
				"*.huggingface.co",
				"*.hf.co",
				"*.hf.space",
			},
			Icon: svgBranded("HF", "#ffd21e", "#ff9d00", "#000000"),
		},
		{
			Key:         "mistral",
			DisplayName: "Mistral AI",
			Description: "Mistral chat + API",
			Patterns: []string{
				"*.mistral.ai",
			},
			Icon: svgBranded("M", "#ff7000", "#ffd200", "#ffffff"),
		},
		{
			Key:         "kimi",
			DisplayName: "Kimi / Moonshot AI",
			Description: "Kimi chat, Moonshot API/platform, Kimi file + image CDN",
			Patterns: []string{
				"*.kimi.com",    // chat (www.kimi.com), platform.kimi.com, api.kimi.com
				"*.kimi.ai",     // international site, platform.kimi.ai, statics.kimi.ai
				"*.moonshot.cn", // kimi.moonshot.cn, api/platform (CN), statics + kimi-file/kimi-img CDN
				"*.moonshot.ai", // api.moonshot.ai, platform.moonshot.ai (international)
			},
			Icon: svgKimi(),
		},
		{
			Key:         "grok",
			DisplayName: "Grok / xAI",
			Description: "Grok chat, xAI API/console, Grok-on-X surface + user content",
			Patterns: []string{
				"*.grok.com",
				"*.x.ai",
				"*.xai-cdn.com",
				"*.grokusercontent.com", // images/files Grok serves back (cf. oaiusercontent.com)
				"grok.x.com",            // Grok product surface reached via "sign in with X"
			},
			Icon: svgGrok(),
		},
		{
			Key:         "x",
			DisplayName: "X (Twitter)",
			Description: "X / Twitter web/app, link shortener, image CDN",
			Patterns: []string{
				"*.x.com",
				"*.twitter.com",
				"*.t.co",
				"*.twimg.com",
				"*.twttr.com",
				"*.twimg.org",
				"*.twimg.co",
			},
			Icon: svgX(),
		},
		{
			Key:         "telegram",
			DisplayName: "Telegram",
			Description: "Telegram web/app, Telegram CDN, t.me links, MTProto data-center IPs (Desktop)",
			Patterns: []string{
				"*.telegram.org",
				"*.telegram.me",
				"*.t.me",
				"*.tdesktop.com",
				"*.cdn-telegram.org",
				"*.telegram-cdn.org",
				"*.telesco.pe",
				"*.telegra.ph",
				"*.graph.org",
				// Telegram Desktop dials its MTProto data centers by hardcoded
				// IP and never issues a DNS query for them, so the domain
				// patterns above can't catch the app's core traffic. These are
				// Telegram's published DC ranges (AS62041/AS62014/AS59930);
				// as IP/CIDR route rules they pin the app through the proxy.
				// IPv4 only — v6 egress via the proxy utun isn't guaranteed.
				"149.154.160.0/20",
				"91.108.4.0/22",
				"91.108.8.0/22",
				"91.108.12.0/22",
				"91.108.16.0/22",
				"91.108.20.0/22",
				"91.108.56.0/22",
				"91.105.192.0/23",
				"95.161.64.0/20",
			},
			Icon: svgTelegram(),
		},
		{
			Key:         "meta",
			DisplayName: "Meta (Facebook / Instagram / WhatsApp)",
			Description: "Facebook, Instagram, WhatsApp, Messenger, Meta CDNs",
			Patterns: []string{
				"*.facebook.com",
				"*.facebook.net",
				"*.fbcdn.net",
				"*.fbsbx.com",
				"*.fb.com",
				"*.fb.gg",
				"*.fb.me",
				"*.facebookmail.com",
				"*.messenger.com",
				"*.m.me",
				"*.instagram.com",
				"*.cdninstagram.com",
				"*.igcdn.com",
				"*.ig.me",
				"*.whatsapp.com",
				"*.whatsapp.net",
				"*.wa.me",
				"*.meta.com",
				"*.threads.net",
				"*.threads.com",
			},
			Icon: svgMeta(),
		},
		{
			Key:         "youtube",
			DisplayName: "YouTube",
			Description: "YouTube web/app, video CDN, thumbnails",
			Patterns: []string{
				"*.youtube.com",
				"*.youtu.be",
				"*.youtube-nocookie.com",
				"*.googlevideo.com",
				"*.ytimg.com",
				"*.ggpht.com",
				"youtubei.googleapis.com",
			},
			Icon: svgYouTube(),
		},
		{
			Key:         "spotify",
			DisplayName: "Spotify",
			Description: "Spotify app/web, audio + image CDN (incl. the Akamai audio edge)",
			Patterns: []string{
				"*.spotify.com",
				"*.scdn.co",
				"*.spotifycdn.com",
				"*.spotifycdn.net",
				"*.pscdn.co",
				"*.spoti.fi",
				// Akamai audio edge. apresolve hands out either Fastly
				// (audio-fa.scdn.co, covered above) or these. Listed one by one
				// because the matcher is "*.suffix" only and *.akamaized.net
				// would swallow every other service's Akamai traffic.
				"audio-ak-spotify-com.akamaized.net",
				"audio4-ak-spotify-com.akamaized.net",
				"audio-akp-quic-spotify-com.akamaized.net",
				"heads-ak-spotify-com.akamaized.net",
				"heads4-ak-spotify-com.akamaized.net",
				"*.anchor.fm", // Spotify for Podcasters episode audio
			},
			Icon: svgSpotify(),
		},
		{
			Key:         "pandora",
			DisplayName: "Pandora",
			Description: "Pandora radio web/app, audio + album-art CDN",
			Patterns: []string{
				"*.pandora.com",
				"*.p-cdn.com",        // audio streams + album art
				"*.pandoramedia.com", // corporate / API surface
				"*.pdora.co",         // share links
			},
			Icon: svgPandora(),
		},
		{
			Key:         "soundcloud",
			DisplayName: "SoundCloud",
			Description: "SoundCloud web/app + media CDN",
			Patterns: []string{
				"*.soundcloud.com",
				"*.sndcdn.com",
			},
			Icon: svgSoundCloud(),
		},
		{
			Key:         "jetbrains",
			DisplayName: "JetBrains",
			Description: "IDEs, Toolbox, account, plugins, AI Assistant",
			Patterns: []string{
				"*.jetbrains.com",
				"*.jetbrains.space",
				"*.jetbrains.ai",
				"*.jetbrains.team",
				"*.jetbrains.dev",
				"*.jetbrains.org",
				"*.intellij.net",
				"*.intellij.com",
				"*.kotlinlang.org",
				"*.kotl.in",
				"*.jb.gg",
				"*.youtrack.cloud",
				"*.teamcity.com",
			},
			Icon: svgJetBrains(),
		},
		{
			Key:         "vscode",
			DisplayName: "Visual Studio Code",
			Description: "VS Code updates, the extension marketplace and the CDNs its payloads stream from, extension dependency downloads, vscode.dev, Settings Sync, the experiment service and dev tunnels. GitHub Copilot has its own group; go.microsoft.com (link forwarding) belongs to Microsoft and raw.githubusercontent.com to GitHub, so neither is included.",
			Patterns: []string{
				// Product site and the update feed the editor polls on launch.
				// Exact hosts, not *.visualstudio.com: that wildcard is Azure
				// DevOps' too and stays with the microsoft group.
				"code.visualstudio.com",
				"update.code.visualstudio.com",
				// Where the update and extension payloads actually come from.
				// PRSS is Microsoft's shared release service, so the host is
				// pinned exactly — the rest of prss.microsoft.com is other
				// products' downloads.
				"vscode.download.prss.microsoft.com",
				"vscode.blob.core.windows.net", // legacy download blob
				"az764295.vo.msecnd.net",       // legacy update CDN, still hit by old builds
				// Marketplace API plus the CDN the .vsix files stream from
				// (gallery.vsassets.io, gallerycdn.vsassets.io).
				"marketplace.visualstudio.com",
				"*.vsassets.io",
				"*.vscode-unpkg.net",
				// Web editor and the CDN serving its assets. (No webview host
				// here on purpose: webviews render from the vscode-webview://
				// scheme locally — vscode-webview.net does not resolve.)
				"*.vscode.dev",
				"*.vscode-cdn.net",
				// Where extensions fetch their own binary dependencies from —
				// the C/C++ and C# extensions are unusable without it.
				"download.visualstudio.microsoft.com",
				// Settings Sync (stable + insiders).
				"vscode-sync.trafficmanager.net",
				"vscode-sync-insiders.trafficmanager.net",
				// Experiment/flighting service the editor consults at startup.
				"default.exp-tas.com",
				// Remote development: the tunnels control plane and its
				// regional clusters, plus the per-tunnel forwarding hosts.
				"*.tunnels.api.visualstudio.com",
				"*.devtunnels.ms",
				// External-link redirector the editor opens links through.
				"vscode-redirect.azurewebsites.net",
				// Marketplace badges rendered in extension READMEs.
				"vsmarketplacebadges.dev",
			},
			Icon: svgVSCode(),
		},
		{
			Key:         "github",
			DisplayName: "GitHub",
			Description: "GitHub web/API, raw content, assets, Pages, GHCR",
			Patterns: []string{
				"*.github.com",
				"*.githubusercontent.com",
				"*.githubassets.com",
				"*.github.io",
				"*.github.dev",
				"*.githubapp.com",
				"*.ghcr.io",
			},
			Icon: svgGitHub(),
		},
		{
			Key:         "docker",
			DisplayName: "Docker",
			Description: "Docker Hub, registry, Desktop updates",
			Patterns: []string{
				"*.docker.com",
				"*.docker.io",
			},
			Icon: svgDocker(),
		},
		{
			Key:         "kubernetes",
			DisplayName: "Kubernetes / k3s",
			Description: "kubectl/k8s releases + registry.k8s.io, k3s/Rancher, Helm, Quay, GHCR images",
			Patterns: []string{
				"*.kubernetes.io",
				"*.k8s.io",  // dl/cdn.dl (kubectl, kubeadm), pkgs (apt/yum), registry.k8s.io, sigs (kind)
				"*.pkg.dev", // registry.k8s.io redirects blob pulls to <region>-docker.pkg.dev
				"*.k8s.gcr.io",
				"*.k3s.io", // get.k3s.io install script + update channels
				"*.k3d.io",
				"*.rancher.com",
				"*.rancher.io",
				"*.helm.sh", // get.helm.sh binaries, charts
				"*.artifacthub.io",
				"*.quay.io", // quay.io + cdn*.quay.io blob CDN
				"quayio-production-s3.s3.amazonaws.com",
				"*.ghcr.io",
				"*.k8slens.dev",
			},
			Icon: svgKubernetes(),
		},
		{
			Key:         "homebrew",
			DisplayName: "Homebrew",
			Description: "Homebrew formulae/taps + bottle downloads (GHCR / githubusercontent)",
			Patterns: []string{
				"*.brew.sh",
				"*.ghcr.io",
				"*.githubusercontent.com",
			},
			Icon: svgHomebrew(),
		},
		// Developer package registries / toolchains. These sit before
		// android-studio deliberately: android-studio also lists the Maven and
		// Gradle hosts, and GroupForKey takes the first match, so the more
		// specific "maven" group should own repo1.maven.org / gradle.org while
		// android-studio keeps the AOSP/SDK hosts.
		{
			Key:         "python",
			DisplayName: "Python / pip",
			Description: "PyPI + the wheel CDN, python.org downloads, uv/ruff, conda/Anaconda",
			Patterns: []string{
				"*.pypi.org",
				"*.pythonhosted.org", // files.pythonhosted.org — where wheels/sdists actually download from
				"*.python.org",
				"*.pypa.io",
				"*.astral.sh", // uv, ruff
				"*.anaconda.com",
				"*.anaconda.org",
				"*.conda.io",
				"*.continuum.io",
				"*.readthedocs.io",
				"*.readthedocs.org",
			},
			Icon: svgPython(),
		},
		{
			Key:         "golang",
			DisplayName: "Go",
			Description: "Module proxy + checksum DB, go.dev / pkg.go.dev, toolchain downloads, common GOPROXY mirrors",
			Patterns: []string{
				"*.golang.org", // proxy.golang.org, sum.golang.org, index.golang.org
				"*.go.dev",     // go.dev, pkg.go.dev
				"*.golang.dev",
				"*.gopkg.in",
				"*.goproxy.io",
				"*.goproxy.cn",
				"dl.google.com", // go.dev/dl redirects the tarballs/pkgs here
			},
			Icon: svgGo(),
		},
		{
			Key:         "maven",
			DisplayName: "Maven / Gradle (JVM)",
			Description: "Maven Central, Sonatype, Gradle + plugin portal, JitPack, JDK distributions",
			Patterns: []string{
				"*.maven.org", // repo1.maven.org
				"*.maven.apache.org",
				"*.mvnrepository.com",
				"*.sonatype.com",
				"*.sonatype.org", // oss.sonatype.org, s01.oss.sonatype.org
				"*.gradle.org",   // services.gradle.org, plugins.gradle.org
				"*.gradle.com",
				"*.jitpack.io",
				"*.clojars.org",
				"maven.google.com",
				// JDK distributions the build tools fetch toolchains from.
				"*.adoptium.net",
				"*.adoptopenjdk.net",
				"*.azul.com",
			},
			Icon: svgMaven(),
		},
		{
			Key:         "npm",
			DisplayName: "npm / Node.js",
			Description: "npm registry, Node/Yarn/pnpm/Bun/Deno downloads, jsDelivr + unpkg CDNs",
			Patterns: []string{
				"*.npmjs.org", // registry.npmjs.org
				"*.npmjs.com",
				"*.nodejs.org",
				"*.nodesource.com",
				"*.yarnpkg.com",
				"*.pnpm.io",
				"*.bun.sh",
				"*.bun.com",
				"*.deno.land",
				"*.deno.com",
				"*.jsr.io",
				"*.unpkg.com",
				"*.jsdelivr.net",
				"*.jsdelivr.com",
				"*.esm.sh",
				"cdnjs.cloudflare.com",
			},
			Icon: svgNpm(),
		},
		{
			Key:         "rust",
			DisplayName: "Rust / crates.io",
			Description: "crates.io registry + index, rustup toolchains, docs.rs",
			Patterns: []string{
				"*.crates.io", // static.crates.io, index.crates.io
				"*.rust-lang.org",
				"*.rustup.rs",
				"*.docs.rs",
				"*.rs.dev",
			},
			Icon: svgRust(),
		},
		{
			Key:         "ruby",
			DisplayName: "Ruby / RubyGems",
			Description: "RubyGems registry, ruby-lang downloads, Bundler",
			Patterns: []string{
				"*.rubygems.org",
				"*.ruby-lang.org",
				"*.bundler.io",
				"*.rvm.io",
				"*.ruby-china.com",
			},
			Icon: svgRuby(),
		},
		{
			Key:         "dotnet",
			DisplayName: ".NET / NuGet",
			Description: "NuGet registry, .NET SDK/runtime downloads, dotnet.microsoft.com",
			Patterns: []string{
				"*.nuget.org",
				"*.dot.net",
				"dotnet.microsoft.com",
				"builds.dotnet.microsoft.com",
				"dotnetcli.azureedge.net",
				"dotnetbuilds.azureedge.net",
				"dotnetcli.blob.core.windows.net",
			},
			Icon: svgDotNet(),
		},
		{
			Key:         "php",
			DisplayName: "PHP / Composer",
			Description: "Packagist registry, Composer installer, php.net downloads",
			Patterns: []string{
				"*.packagist.org",
				"*.getcomposer.org",
				"*.php.net",
			},
			Icon: svgPHP(),
		},
		{
			Key:         "hashicorp",
			DisplayName: "HashiCorp / Terraform",
			Description: "Terraform + provider registry, releases.hashicorp.com, Vault/Consul/Nomad",
			Patterns: []string{
				"*.hashicorp.com",
				"*.terraform.io",
				"*.vagrantup.com",
				"*.vagrantcloud.com",
			},
			Icon: svgTerraform(),
		},
		{
			Key:         "android-studio",
			DisplayName: "Android Studio",
			Description: "Android SDK/AOSP, Gradle, Maven Central",
			Patterns: []string{
				"*.android.com",
				"*.googlesource.com",
				"*.gradle.org",
				"*.gradle.com",
				"*.maven.org",
				"*.maven.apache.org",
				"*.sonatype.com",
				"maven.google.com",
				"dl.google.com",
			},
			Icon: svgAndroidStudio(),
		},
		{
			Key:         "notion",
			DisplayName: "Notion",
			Description: "Notion app/web, published sites, static + user-content CDNs",
			Patterns: []string{
				"*.notion.so",
				"*.notion.com",
				"*.notion.site",
				"*.notion-static.com",
				"*.notionusercontent.com",
				"*.makenotion.com",
				"*.cron.com", // Notion Calendar (formerly Cron)
			},
			Icon: svgNotion(),
		},
		{
			Key:         "figma",
			DisplayName: "Figma",
			Description: "Figma design/FigJam app, desktop client, asset CDN, published Sites",
			Patterns: []string{
				"*.figma.com",
				"*.figmausercontent.com", // file thumbnails, exported assets
				"*.figma.site",           // Figma Sites publishing domain
				"*.figma-alpha-api.s3.us-west-2.amazonaws.com",
			},
			Icon: svgFigma(),
		},
		{
			Key:         "atlassian",
			DisplayName: "Atlassian / Trello",
			Description: "Trello, Jira, Confluence, Bitbucket, Opsgenie, Statuspage, Loom",
			Patterns: []string{
				"*.trello.com",
				"*.trellocdn.com",
				"*.trello-attachments.com", // legacy card attachment host
				"*.atlassian.com",
				"*.atlassian.net", // per-tenant Jira/Confluence cloud sites
				"*.atlassian.io",
				"*.atlassian.dev", // Forge developer platform
				"*.atl-paas.net",  // Connect/Forge app + CDN backend
				"*.jira.com",
				"*.bitbucket.org",
				"*.bitbucket.io", // Bitbucket Pages
				"*.sourcetreeapp.com",
				"*.opsgenie.com",
				"*.statuspage.io",
				"*.loom.com", // Loom, acquired by Atlassian
			},
			Icon: svgAtlassian(),
		},
		{
			Key:         "medium",
			DisplayName: "Medium",
			Description: "Medium web/app, member publications, image + static CDNs",
			Patterns: []string{
				// Covers *.medium.com member subdomains plus the CDNs,
				// which all live under it (miro, cdn-images-1,
				// cdn-static-1, cdn-client, glyph).
				"*.medium.com",
			},
			Icon: svgMedium(),
		},
		{
			Key:         "airbnb",
			DisplayName: "Airbnb",
			Description: "Airbnb web/app, localized country sites, photo CDN, HotelTonight",
			Patterns: []string{
				"*.airbnb.com",
				"*.airbnb.net", // edge/origin hosts the CDN CNAMEs to
				"*.muscache.com",
				"*.airbnb.io",
				"*.airbnb.org", // Airbnb.org nonprofit
				"*.abnb.me",    // share/short links
				"*.hoteltonight.com",
				// Localized storefronts are separate registrable domains, not
				// subdomains of airbnb.com, so each needs its own pattern.
				// The common ones; add more the same way if a market is missed.
				"*.airbnb.co.uk",
				"*.airbnb.ca",
				"*.airbnb.com.au",
				"*.airbnb.de",
				"*.airbnb.fr",
				"*.airbnb.es",
				"*.airbnb.it",
				"*.airbnb.com.tr",
			},
			Icon: svgAirbnb(),
		},
		{
			Key:         "booking",
			DisplayName: "Booking.com",
			Description: "Booking.com web/app, static + photo CDN",
			Patterns: []string{
				"*.booking.com",
				"*.bstatic.com", // photos, JS/CSS bundles
				"*.booking.cn",  // China storefront
				"*.bookingholdings.com",
			},
			Icon: svgBooking(),
		},
		{
			Key:         "apple",
			DisplayName: "Apple (all)",
			Description: "Apple ID / iCloud, App Store, Apple Music / TV / Arcade, Maps, software update, push, developer + the CDNs and steering domains they call. Shazam and Beats included.",
			Patterns: []string{
				// Corporate + every product surface hosted under it
				// (id, apps, music, tv, itunes, gsp*/gs-loc Maps,
				// swscan/swcdn software update, push, developer, …).
				"*.apple.com",
				"*.apple.co",   // marketing short links
				"*.apple.tv",   // Apple TV app / TV+ short domain
				"*.apple.news", // Apple News
				"*.itunes.com",
				"*.appstore.com",
				// iCloud: web app, Drive/Photos payload host, CloudKit
				// backend every third-party iCloud-syncing app talks to.
				"*.icloud.com",
				"*.icloud.net",
				"*.icloud-content.com",
				"*.apple-cloudkit.com",
				// Legacy MobileMe/.Mac addresses still used for Apple ID
				// sign-in and iCloud Mail.
				"*.me.com",
				"*.mac.com",
				// Content/CDN + steering. mzstatic serves all App Store /
				// Music artwork; cdn-apple.com and aaplimg.com are Apple's
				// own edge; apple-dns.net is the CNAME target nearly every
				// apple.com service resolves through, so leaving it out
				// breaks IP-level attribution even when the name is routed.
				"*.mzstatic.com",
				"*.cdn-apple.com",
				"*.aaplimg.com",
				"*.apple-dns.net",
				"*.apple-mapkit.com",        // MapKit JS tiles
				"*.applemediaservices.com",  // Music/TV/News media services
				"*.apple-livephotoskit.com", // Live Photos embeds
				"*.appleiphonecell.com",     // captive-portal reachability probe
				// Apple-owned brands on their own apexes.
				"*.shazam.com",
				"*.beatsbydre.com",
			},
			Icon: svgApple(),
		},
		{
			Key:         "sony",
			DisplayName: "Sony / PlayStation",
			Description: "PlayStation Network (sign-in, Store, downloads, party), Sony corporate/support, Sony Music, Sony Pictures, Crunchyroll",
			Patterns: []string{
				// PlayStation: web + app surfaces on .com, and the whole
				// PSN backend (np/auth, dl content delivery, community) on
				// .net — both are needed, they are separate apexes.
				"*.playstation.com",
				"*.playstation.net",
				"*.playstationnetwork.com",
				"*.sonyentertainmentnetwork.com", // PSN account/legacy SEN
				"*.scea.com",                     // legacy SCEA/SIE endpoints
				"*.sonyinteractive.com",          // Sony Interactive Entertainment
				// Corporate, product support and firmware downloads.
				"*.sony.com",
				"*.sony.net",
				"*.sony.co.jp",
				// Sony-owned media brands on their own apexes.
				"*.sonymusic.com",
				"*.sonypictures.com",
				"*.crunchyroll.com",
				"*.sonyliv.com",
			},
			Icon: svgSony(),
		},
		{
			Key:         "netflix",
			DisplayName: "Netflix",
			Description: "Netflix web/app, video (Open Connect) and image CDNs",
			Patterns: []string{
				"*.netflix.com",
				"*.netflix.net",
				"*.nflxvideo.net",
				"*.nflximg.net",
				"*.nflximg.com",
				"*.nflxext.com",
				"*.nflxso.net",
				"*.nflxsearch.net",
			},
			Icon: svgNetflix(),
		},
		{
			Key:         "twitch",
			DisplayName: "Twitch",
			Description: "Twitch web/app, live video edge, extensions, static CDN",
			Patterns: []string{
				"*.twitch.tv",
				"*.ttvnw.net",
				"*.jtvnw.net",
				"*.twitchcdn.net",
				"*.twitchsvc.net",
				"*.ext-twitch.tv",
			},
			Icon: svgTwitch(),
		},
		{
			Key:         "amazon",
			DisplayName: "Amazon / Prime Video",
			Description: "Amazon storefronts, product images, Prime Video. Not AWS: amazonaws.com hosts other companies' sites",
			Patterns: []string{
				"*.amazon.com",
				"*.amazon.co.uk",
				"*.amazon.de",
				"*.amazon.fr",
				"*.amazon.it",
				"*.amazon.es",
				"*.amazon.ca",
				"*.amazon.co.jp",
				"*.amazon.in",
				"*.amazon.com.tr",
				"*.amazon.ae",
				"*.media-amazon.com",
				"*.ssl-images-amazon.com",
				"*.images-amazon.com",
				"*.primevideo.com",
				"*.amazonvideo.com",
				"*.aiv-cdn.net",
				"*.aiv-delivery.net",
				"*.pv-cdn.net",
			},
			Icon: svgAmazon(),
		},
		{
			Key:         "reddit",
			DisplayName: "Reddit",
			Description: "Reddit web/app, image/video hosts, static CDN",
			Patterns: []string{
				"*.reddit.com",
				"*.redd.it",
				"*.redditmedia.com",
				"*.redditstatic.com",
				"*.reddituploads.com",
				"*.redditspace.com",
			},
			Icon: svgReddit(),
		},
		{
			Key:         "tiktok",
			DisplayName: "TikTok",
			Description: "TikTok web/app, API, video + image CDNs",
			Patterns: []string{
				"*.tiktok.com",
				"*.tiktokv.com",
				"*.tiktokv.us",
				"*.tiktokv.eu",
				"*.tiktokcdn.com",
				"*.tiktokcdn-us.com",
				"*.tiktokcdn-eu.com",
				"*.ttwstatic.com",
				"*.ibytedtos.com",
				"*.ibyteimg.com",
				"*.byteoversea.com",
				"*.muscdn.com",
			},
			Icon: svgTikTok(),
		},
		{
			Key:         "discord",
			DisplayName: "Discord",
			Description: "Discord app/web, gateway, media + attachment CDN, voice",
			Patterns: []string{
				"*.discord.com",
				"*.discord.gg",
				"*.discordapp.com",
				"*.discordapp.net",
				"*.discord.media",
				"*.discordcdn.com",
				"*.discord.dev",
				"*.discord.new",
				"*.discordstatus.com",
				"*.dis.gd",
			},
			Icon: svgDiscord(),
		},
		{
			Key:         "slack",
			DisplayName: "Slack",
			Description: "Slack app/web, edge, files + image proxy",
			Patterns: []string{
				"*.slack.com",
				"*.slack-edge.com",
				"*.slack-imgs.com",
				"*.slack-files.com",
				"*.slack-msgs.com",
				"*.slack-core.com",
				"*.slack-redir.net",
				"*.slackb.com",
			},
			Icon: svgSlack(),
		},
		{
			Key:         "zoom",
			DisplayName: "Zoom",
			Description: "Zoom meetings app/web and its media servers",
			Patterns: []string{
				"*.zoom.us",
				"*.zoom.com",
				"*.zoomgov.com",
			},
			Icon: svgZoom(),
		},
		{
			Key:         "dropbox",
			DisplayName: "Dropbox",
			Description: "Dropbox app/web, API, file content + static CDN",
			Patterns: []string{
				"*.dropbox.com",
				"*.dropboxapi.com",
				"*.dropboxusercontent.com",
				"*.dropboxstatic.com",
				"*.getdropbox.com",
				"*.db.tt",
			},
			Icon: svgDropbox(),
		},
		{
			Key:         "steam",
			DisplayName: "Steam",
			Description: "Steam store, community, downloads + content servers, Valve",
			Patterns: []string{
				"*.steampowered.com",
				"*.steamcommunity.com",
				"*.steamstatic.com",
				"*.steamcontent.com",
				"*.steamserver.net",
				"*.steamusercontent.com",
				"*.steamgames.com",
				"*.steam-chat.com",
				"*.valvesoftware.com",
			},
			Icon: svgSteam(),
		},
		{
			Key:         "snapchat",
			DisplayName: "Snapchat",
			Description: "Snapchat app/web, Snap API, media CDNs",
			Patterns: []string{
				"*.snapchat.com",
				"*.snap.com",
				"*.sc-cdn.net",
				"*.sc-static.net",
				"*.sc-prod.net",
				"*.snapkit.com",
				"*.snapads.com",
			},
			Icon: svgSnapchat(),
		},
		{
			Key:         "pinterest",
			DisplayName: "Pinterest",
			Description: "Pinterest web/app, image CDN, short links",
			Patterns: []string{
				"*.pinterest.com",
				"*.pinimg.com",
				"*.pin.it",
				"*.pinterest.co.uk",
				"*.pinterest.de",
				"*.pinterest.fr",
			},
			Icon: svgPinterest(),
		},
		{
			Key:         "signal",
			DisplayName: "Signal",
			Description: "Signal messenger: chat, CDN, group links",
			Patterns: []string{
				"*.signal.org",
				"*.whispersystems.org",
				"*.signal.art",
				"*.signal.group",
				"*.signal.me",
			},
			Icon: svgSignal(),
		},
		{
			Key:         "viber",
			DisplayName: "Viber",
			Description: "Viber messenger app, media + API hosts",
			Patterns: []string{
				"*.viber.com",
				"*.viber.io",
			},
			Icon: svgViber(),
		},
		{
			Key:         "wechat",
			DisplayName: "WeChat",
			Description: "WeChat / Weixin app and web (only its own qq.com hosts, not all of QQ)",
			Patterns: []string{
				"*.wechat.com",
				"*.weixin.qq.com",
				"*.wx.qq.com",
				"*.wechatapp.com",
				"*.wechatpay.com",
			},
			Icon: svgWeChat(),
		},
		{
			Key:         "deezer",
			DisplayName: "Deezer",
			Description: "Deezer app/web, audio + image CDN",
			Patterns: []string{
				"*.deezer.com",
				"*.dzcdn.net",
			},
			Icon: svgDeezer(),
		},
		{
			Key:         "tidal",
			DisplayName: "Tidal",
			Description: "Tidal app/web and streaming hosts",
			Patterns: []string{
				"*.tidal.com",
				"*.tidalhifi.com",
			},
			Icon: svgTidal(),
		},
		{
			Key:         "disney-plus",
			DisplayName: "Disney+",
			Description: "Disney+ app/web, BAMTech/Disney Streaming playback + CDNs",
			Patterns: []string{
				"*.disneyplus.com",
				"*.disney-plus.net",
				"*.dssott.com",
				"*.bamgrid.com",
				"*.disneystreaming.com",
			},
			Icon: svgDisneyPlus(),
		},
		{
			Key:         "max",
			DisplayName: "Max (HBO)",
			Description: "Max / HBO Max app/web and playback CDN",
			Patterns: []string{
				"*.max.com",
				"*.hbomax.com",
				"*.hbo.com",
				"*.hbomaxcdn.com",
			},
			Icon: svgMax(),
		},
		{
			Key:         "hulu",
			DisplayName: "Hulu",
			Description: "Hulu app/web, streams + image CDN",
			Patterns: []string{
				"*.hulu.com",
				"*.hulustream.com",
				"*.huluim.com",
			},
			Icon: svgHulu(),
		},
		{
			Key:         "vimeo",
			DisplayName: "Vimeo",
			Description: "Vimeo web/player, video CDN",
			Patterns: []string{
				"*.vimeo.com",
				"*.vimeocdn.com",
			},
			Icon: svgVimeo(),
		},
		{
			Key:         "epic-games",
			DisplayName: "Epic Games",
			Description: "Epic Games Store/launcher, Fortnite, Unreal Engine, Easy Anti-Cheat",
			Patterns: []string{
				"*.epicgames.com",
				"*.epicgames.dev",
				"*.epicgames.net",
				"*.unrealengine.com",
				"*.fortnite.com",
				"*.easyanticheat.net",
			},
			Icon: svgEpicGames(),
		},
		{
			Key:         "riot-games",
			DisplayName: "Riot Games",
			Description: "Riot Client, League of Legends, Valorant",
			Patterns: []string{
				"*.riotgames.com",
				"*.riotcdn.net",
				"*.leagueoflegends.com",
				"*.playvalorant.com",
				"*.pvp.net",
			},
			Icon: svgRiotGames(),
		},
		{
			Key:         "roblox",
			DisplayName: "Roblox",
			Description: "Roblox app/web, game + asset CDN",
			Patterns: []string{
				"*.roblox.com",
				"*.rbxcdn.com",
				"*.rbx.com",
				"*.robloxlabs.com",
			},
			Icon: svgRoblox(),
		},
		{
			Key:         "wikipedia",
			DisplayName: "Wikipedia",
			Description: "Wikipedia and the Wikimedia sister sites + media upload host",
			Patterns: []string{
				"*.wikipedia.org",
				"*.wikimedia.org",
				"*.wiktionary.org",
				"*.wikidata.org",
				"*.mediawiki.org",
				"*.wikibooks.org",
				"*.wikiquote.org",
				"*.wikisource.org",
				"*.wikivoyage.org",
				"*.wikinews.org",
				"*.wikiversity.org",
			},
			Icon: svgWikipedia(),
		},
		{
			Key:         "stackoverflow",
			DisplayName: "Stack Overflow",
			Description: "Stack Overflow and the Stack Exchange network, static CDN",
			Patterns: []string{
				"*.stackoverflow.com",
				"*.stackexchange.com",
				"*.sstatic.net",
				"*.serverfault.com",
				"*.superuser.com",
				"*.askubuntu.com",
				"*.mathoverflow.net",
				"*.stackauth.com",
			},
			Icon: svgStackOverflow(),
		},
		{
			Key:         "canva",
			DisplayName: "Canva",
			Description: "Canva editor web/app and its asset hosts",
			Patterns: []string{
				"*.canva.com",
				"*.canva.dev",
			},
			Icon: svgCanva(),
		},
		{
			Key:         "duolingo",
			DisplayName: "Duolingo",
			Description: "Duolingo app/web",
			Patterns: []string{
				"*.duolingo.com",
			},
			Icon: svgDuolingo(),
		},
		{
			Key:         "paypal",
			DisplayName: "PayPal",
			Description: "PayPal checkout/app, static assets, Braintree, Venmo",
			Patterns: []string{
				"*.paypal.com",
				"*.paypalobjects.com",
				"*.paypal.me",
				"*.braintreegateway.com",
				"*.venmo.com",
			},
			Icon: svgPayPal(),
		},
		{
			Key:         "ebay",
			DisplayName: "eBay",
			Description: "eBay storefronts, images, static assets",
			Patterns: []string{
				"*.ebay.com",
				"*.ebayimg.com",
				"*.ebaystatic.com",
				"*.ebaydesc.com",
				"*.ebay.co.uk",
				"*.ebay.de",
			},
			Icon: svgEbay(),
		},
		{
			Key:         "aliexpress",
			DisplayName: "AliExpress / Alibaba",
			Description: "AliExpress and Alibaba storefronts plus their shared alicdn asset CDN",
			Patterns: []string{
				"*.aliexpress.com",
				"*.aliexpress.us",
				"*.aliexpress.ru",
				"*.alibaba.com",
				"*.alicdn.com",
			},
			Icon: svgAliExpress(),
		},
		{
			Key:         "proton",
			DisplayName: "Proton",
			Description: "Proton Mail, VPN, Drive, Pass accounts and apps",
			Patterns: []string{
				"*.proton.me",
				"*.protonmail.com",
				"*.protonmail.ch",
				"*.protonvpn.com",
				"*.pm.me",
				"*.protonstatus.com",
			},
			Icon: svgProton(),
		},
		{
			Key:         "line",
			DisplayName: "LINE",
			Description: "LINE messenger app, stickers + media CDNs",
			Patterns: []string{
				"*.line.me",
				"*.line-apps.com",
				"*.line-scdn.net",
				"*.line-cdn.net",
				"*.linecorp.com",
			},
			Icon: svgLine(),
		},
		{
			Key:         "kakao",
			DisplayName: "KakaoTalk",
			Description: "KakaoTalk messenger and Kakao services, CDN",
			Patterns: []string{
				"*.kakao.com",
				"*.kakaocdn.net",
				"*.kakao.co.kr",
				"*.daumcdn.net",
			},
			Icon: svgKakao(),
		},
		{
			Key:         "bluesky",
			DisplayName: "Bluesky",
			Description: "Bluesky app/web, PDS + relay hosts",
			Patterns: []string{
				"*.bsky.app",
				"*.bsky.social",
				"*.bsky.network",
				"*.bsky.chat",
			},
			Icon: svgBluesky(),
		},
		{
			Key:         "tumblr",
			DisplayName: "Tumblr",
			Description: "Tumblr web/app and media CDN",
			Patterns: []string{
				"*.tumblr.com",
			},
			Icon: svgTumblr(),
		},
		{
			Key:         "quora",
			DisplayName: "Quora",
			Description: "Quora web/app and CDN",
			Patterns: []string{
				"*.quora.com",
				"*.quoracdn.net",
			},
			Icon: svgQuora(),
		},
		{
			Key:         "vk",
			DisplayName: "VK",
			Description: "VK (VKontakte) web/app, user content, audio/video CDNs",
			Patterns: []string{
				"*.vk.com",
				"*.vk.me",
				"*.userapi.com",
				"*.vkuser.net",
				"*.vk-cdn.net",
				"*.vkuseraudio.net",
				"*.vkuservideo.net",
			},
			Icon: svgVk(),
		},
		{
			Key:         "matrix",
			DisplayName: "Matrix / Element",
			Description: "Matrix.org homeserver and the Element client",
			Patterns: []string{
				"*.matrix.org",
				"*.element.io",
			},
			Icon: svgMatrix(),
		},
		{
			Key:         "substack",
			DisplayName: "Substack",
			Description: "Substack newsletters, app and media CDN",
			Patterns: []string{
				"*.substack.com",
				"*.substackcdn.com",
			},
			Icon: svgSubstack(),
		},
		{
			Key:         "patreon",
			DisplayName: "Patreon",
			Description: "Patreon web/app and media CDN",
			Patterns: []string{
				"*.patreon.com",
				"*.patreonusercontent.com",
			},
			Icon: svgPatreon(),
		},
		{
			Key:         "audible",
			DisplayName: "Audible",
			Description: "Audible audiobooks app/web",
			Patterns: []string{
				"*.audible.com",
				"*.audible.co.uk",
				"*.audible.de",
				"*.audible.fr",
				"*.audible.ca",
			},
			Icon: svgAudible(),
		},
		{
			Key:         "bandcamp",
			DisplayName: "Bandcamp",
			Description: "Bandcamp artist pages and audio/image CDN",
			Patterns: []string{
				"*.bandcamp.com",
				"*.bcbits.com",
			},
			Icon: svgBandcamp(),
		},
		{
			Key:         "plex",
			DisplayName: "Plex",
			Description: "Plex app, account and relay hosts (plex.direct is your own server)",
			Patterns: []string{
				"*.plex.tv",
				"*.plex.direct",
				"*.plex.app",
			},
			Icon: svgPlex(),
		},
		{
			Key:         "paramount-plus",
			DisplayName: "Paramount+",
			Description: "Paramount+ app/web and playback CDN",
			Patterns: []string{
				"*.paramountplus.com",
				"*.pplusstatic.com",
				"*.cbsivideo.com",
			},
			Icon: svgParamountPlus(),
		},
		{
			Key:         "peacock",
			DisplayName: "Peacock",
			Description: "Peacock app/web and playback hosts",
			Patterns: []string{
				"*.peacocktv.com",
				"*.peacocktv.net",
			},
			Icon: svgPeacock(),
		},
		{
			Key:         "dailymotion",
			DisplayName: "Dailymotion",
			Description: "Dailymotion web/player and video CDN",
			Patterns: []string{
				"*.dailymotion.com",
				"*.dmcdn.net",
				"*.dm-event.net",
			},
			Icon: svgDailymotion(),
		},
		{
			Key:         "imdb",
			DisplayName: "IMDb",
			Description: "IMDb web/app",
			Patterns: []string{
				"*.imdb.com",
			},
			Icon: svgImdb(),
		},
		{
			Key:         "kick",
			DisplayName: "Kick",
			Description: "Kick live streaming web/app",
			Patterns: []string{
				"*.kick.com",
			},
			Icon: svgKick(),
		},
		{
			Key:         "box",
			DisplayName: "Box",
			Description: "Box cloud storage web/app and file hosts",
			Patterns: []string{
				"*.box.com",
				"*.boxcdn.net",
				"*.box.net",
				"*.boxcloud.com",
			},
			Icon: svgBox(),
		},
		{
			Key:         "evernote",
			DisplayName: "Evernote",
			Description: "Evernote web/app and sync hosts",
			Patterns: []string{
				"*.evernote.com",
			},
			Icon: svgEvernote(),
		},
		{
			Key:         "todoist",
			DisplayName: "Todoist",
			Description: "Todoist app/web",
			Patterns: []string{
				"*.todoist.com",
			},
			Icon: svgTodoist(),
		},
		{
			Key:         "asana",
			DisplayName: "Asana",
			Description: "Asana app/web",
			Patterns: []string{
				"*.asana.com",
			},
			Icon: svgAsana(),
		},
		{
			Key:         "monday",
			DisplayName: "monday.com",
			Description: "monday.com work OS app/web",
			Patterns: []string{
				"*.monday.com",
			},
			Icon: svgMonday(),
		},
		{
			Key:         "clickup",
			DisplayName: "ClickUp",
			Description: "ClickUp app/web and attachments",
			Patterns: []string{
				"*.clickup.com",
				"*.clickup-attachments.com",
			},
			Icon: svgClickup(),
		},
		{
			Key:         "airtable",
			DisplayName: "Airtable",
			Description: "Airtable app/web and attachment hosts",
			Patterns: []string{
				"*.airtable.com",
				"*.airtableusercontent.com",
			},
			Icon: svgAirtable(),
		},
		{
			Key:         "miro",
			DisplayName: "Miro",
			Description: "Miro whiteboard app/web",
			Patterns: []string{
				"*.miro.com",
				"*.realtimeboard.com",
			},
			Icon: svgMiro(),
		},
		{
			Key:         "linear",
			DisplayName: "Linear",
			Description: "Linear issue tracker app/web",
			Patterns: []string{
				"*.linear.app",
			},
			Icon: svgLinear(),
		},
		{
			Key:         "obsidian",
			DisplayName: "Obsidian",
			Description: "Obsidian app, sync + publish hosts",
			Patterns: []string{
				"*.obsidian.md",
			},
			Icon: svgObsidian(),
		},
		{
			Key:         "1password",
			DisplayName: "1Password",
			Description: "1Password app/web and sync hosts",
			Patterns: []string{
				"*.1password.com",
				"*.1password.ca",
				"*.1password.eu",
				"*.1passwordusercontent.com",
				"*.agilebits.com",
			},
			Icon: svgOnepassword(),
		},
		{
			Key:         "bitwarden",
			DisplayName: "Bitwarden",
			Description: "Bitwarden vault app/web, identity + API",
			Patterns: []string{
				"*.bitwarden.com",
				"*.bitwarden.eu",
				"*.bitwarden.net",
			},
			Icon: svgBitwarden(),
		},
		{
			Key:         "grammarly",
			DisplayName: "Grammarly",
			Description: "Grammarly app, extension + API hosts",
			Patterns: []string{
				"*.grammarly.com",
				"*.grammarly.io",
				"*.grammarly.net",
			},
			Icon: svgGrammarly(),
		},
		{
			Key:         "deepl",
			DisplayName: "DeepL",
			Description: "DeepL translator app/web and API",
			Patterns: []string{
				"*.deepl.com",
			},
			Icon: svgDeepl(),
		},
		{
			Key:         "webex",
			DisplayName: "Webex",
			Description: "Cisco Webex meetings app/web and media",
			Patterns: []string{
				"*.webex.com",
				"*.wbx2.com",
				"*.ciscospark.com",
			},
			Icon: svgWebex(),
		},
		{
			Key:         "teamviewer",
			DisplayName: "TeamViewer",
			Description: "TeamViewer remote control, account + routing hosts",
			Patterns: []string{
				"*.teamviewer.com",
				"*.teamviewer.net",
			},
			Icon: svgTeamviewer(),
		},
		{
			Key:         "anydesk",
			DisplayName: "AnyDesk",
			Description: "AnyDesk remote desktop, relay + account hosts",
			Patterns: []string{
				"*.anydesk.com",
				"*.net.anydesk.com",
			},
			Icon: svgAnydesk(),
		},
		{
			Key:         "gitlab",
			DisplayName: "GitLab",
			Description: "GitLab.com, registry, Pages, static assets",
			Patterns: []string{
				"*.gitlab.com",
				"*.gitlab.net",
				"*.gitlab-static.net",
				"*.gitlab.io",
			},
			Icon: svgGitlab(),
		},
		{
			Key:         "postman",
			DisplayName: "Postman",
			Description: "Postman app, sync + API network",
			Patterns: []string{
				"*.postman.com",
				"*.getpostman.com",
				"*.pstmn.io",
				"*.postman.co",
			},
			Icon: svgPostman(),
		},
		{
			Key:         "digitalocean",
			DisplayName: "DigitalOcean",
			Description: "DigitalOcean control panel and API (not droplets or Spaces you host)",
			Patterns: []string{
				"*.digitalocean.com",
			},
			Icon: svgDigitalocean(),
		},
		{
			Key:         "replit",
			DisplayName: "Replit",
			Description: "Replit IDE and hosted repls",
			Patterns: []string{
				"*.replit.com",
				"*.repl.co",
				"*.replit.dev",
			},
			Icon: svgReplit(),
		},
		{
			Key:         "duckduckgo",
			DisplayName: "DuckDuckGo",
			Description: "DuckDuckGo search, browser + email protection",
			Patterns: []string{
				"*.duckduckgo.com",
				"*.duck.com",
				"*.ddg.gg",
			},
			Icon: svgDuckduckgo(),
		},
		{
			Key:         "deepseek",
			DisplayName: "DeepSeek",
			Description: "DeepSeek chat app/web and API",
			Patterns: []string{
				"*.deepseek.com",
			},
			Icon: svgDeepseek(),
		},
		{
			Key:         "midjourney",
			DisplayName: "Midjourney",
			Description: "Midjourney web app and image CDN",
			Patterns: []string{
				"*.midjourney.com",
			},
			Icon: svgMidjourney(),
		},
		{
			Key:         "character-ai",
			DisplayName: "Character.AI",
			Description: "Character.AI app/web",
			Patterns: []string{
				"*.character.ai",
			},
			Icon: svgCharacterAi(),
		},
		{
			Key:         "poe",
			DisplayName: "Poe",
			Description: "Poe (Quora) multi-bot chat app/web and CDN",
			Patterns: []string{
				"*.poe.com",
				"*.poecdn.net",
			},
			Icon: svgPoe(),
		},
		{
			Key:         "elevenlabs",
			DisplayName: "ElevenLabs",
			Description: "ElevenLabs voice app/web and API",
			Patterns: []string{
				"*.elevenlabs.io",
			},
			Icon: svgElevenlabs(),
		},
		{
			Key:         "suno",
			DisplayName: "Suno",
			Description: "Suno AI music app/web",
			Patterns: []string{
				"*.suno.com",
				"*.suno.ai",
			},
			Icon: svgSuno(),
		},
		{
			Key:         "openrouter",
			DisplayName: "OpenRouter",
			Description: "OpenRouter LLM gateway app and API",
			Patterns: []string{
				"*.openrouter.ai",
			},
			Icon: svgOpenrouter(),
		},
		{
			Key:         "groq",
			DisplayName: "Groq",
			Description: "Groq LPU inference console and API",
			Patterns: []string{
				"*.groq.com",
			},
			Icon: svgGroq(),
		},
		{
			Key:         "ea",
			DisplayName: "EA",
			Description: "EA app, Origin, EA account and game services",
			Patterns: []string{
				"*.ea.com",
				"*.origin.com",
			},
			Icon: svgEa(),
		},
		{
			Key:         "ubisoft",
			DisplayName: "Ubisoft",
			Description: "Ubisoft Connect launcher, store + game services",
			Patterns: []string{
				"*.ubisoft.com",
				"*.ubi.com",
				"*.ubisoftconnect.com",
				"*.uplay.com",
			},
			Icon: svgUbisoft(),
		},
		{
			Key:         "nintendo",
			DisplayName: "Nintendo",
			Description: "Nintendo accounts, eShop and Switch online services",
			Patterns: []string{
				"*.nintendo.com",
				"*.nintendo.net",
				"*.nintendo.co.jp",
				"*.nintendo.co.uk",
			},
			Icon: svgNintendo(),
		},
		{
			Key:         "gog",
			DisplayName: "GOG",
			Description: "GOG.com store, GOG Galaxy and downloads",
			Patterns: []string{
				"*.gog.com",
				"*.gog-statics.com",
				"*.gogalaxy.com",
			},
			Icon: svgGog(),
		},
		{
			Key:         "chess",
			DisplayName: "Chess.com / Lichess",
			Description: "Chess.com and Lichess sites, apps and CDNs",
			Patterns: []string{
				"*.chess.com",
				"*.chesscomfiles.com",
				"*.lichess.org",
				"*.lichess.ovh",
				"*.lichess1.org",
			},
			Icon: svgChess(),
		},
		{
			Key:         "etsy",
			DisplayName: "Etsy",
			Description: "Etsy marketplace and image CDN",
			Patterns: []string{
				"*.etsy.com",
				"*.etsystatic.com",
			},
			Icon: svgEtsy(),
		},
		{
			Key:         "walmart",
			DisplayName: "Walmart",
			Description: "Walmart storefront and image CDN",
			Patterns: []string{
				"*.walmart.com",
				"*.walmartimages.com",
			},
			Icon: svgWalmart(),
		},
		{
			Key:         "temu",
			DisplayName: "Temu",
			Description: "Temu storefront and image CDN",
			Patterns: []string{
				"*.temu.com",
				"*.kwcdn.com",
			},
			Icon: svgTemu(),
		},
		{
			Key:         "shein",
			DisplayName: "SHEIN",
			Description: "SHEIN storefront and static CDN",
			Patterns: []string{
				"*.shein.com",
				"*.ltwebstatic.com",
			},
			Icon: svgShein(),
		},
		{
			Key:         "binance",
			DisplayName: "Binance",
			Description: "Binance exchange app/web and static CDN",
			Patterns: []string{
				"*.binance.com",
				"*.bnbstatic.com",
				"*.binance.info",
			},
			Icon: svgBinance(),
		},
		{
			Key:         "coinbase",
			DisplayName: "Coinbase",
			Description: "Coinbase exchange and wallet app/web",
			Patterns: []string{
				"*.coinbase.com",
				"*.cbhq.net",
			},
			Icon: svgCoinbase(),
		},
		{
			Key:         "revolut",
			DisplayName: "Revolut",
			Description: "Revolut banking app/web",
			Patterns: []string{
				"*.revolut.com",
			},
			Icon: svgRevolut(),
		},
		{
			Key:         "wise",
			DisplayName: "Wise",
			Description: "Wise (TransferWise) money transfer app/web",
			Patterns: []string{
				"*.wise.com",
				"*.transferwise.com",
			},
			Icon: svgWise(),
		},
		{
			Key:         "uber",
			DisplayName: "Uber",
			Description: "Uber and Uber Eats apps/web",
			Patterns: []string{
				"*.uber.com",
				"*.ubereats.com",
			},
			Icon: svgUber(),
		},
		{
			Key:         "expedia",
			DisplayName: "Expedia",
			Description: "Expedia travel booking",
			Patterns: []string{
				"*.expedia.com",
			},
			Icon: svgExpedia(),
		},
		{
			Key:         "tripadvisor",
			DisplayName: "Tripadvisor",
			Description: "Tripadvisor web/app and image CDN",
			Patterns: []string{
				"*.tripadvisor.com",
				"*.tacdn.com",
			},
			Icon: svgTripadvisor(),
		},
		{
			Key:         "nordvpn",
			DisplayName: "NordVPN",
			Description: "NordVPN app, account and API hosts",
			Patterns: []string{
				"*.nordvpn.com",
				"*.nordcdn.com",
				"*.nordaccount.com",
			},
			Icon: svgNordvpn(),
		},
		{
			Key:         "expressvpn",
			DisplayName: "ExpressVPN",
			Description: "ExpressVPN app, account and API hosts",
			Patterns: []string{
				"*.expressvpn.com",
			},
			Icon: svgExpressvpn(),
		},
		{
			Key:         "mullvad",
			DisplayName: "Mullvad",
			Description: "Mullvad VPN app, account and API",
			Patterns: []string{
				"*.mullvad.net",
			},
			Icon: svgMullvad(),
		},
		{
			Key:         "mozilla",
			DisplayName: "Mozilla",
			Description: "Mozilla and Firefox services: accounts, sync, add-ons, updates (not your browsing)",
			Patterns: []string{
				"*.mozilla.org",
				"*.mozilla.com",
				"*.mozilla.net",
				"*.firefox.com",
				"*.mozgcp.net",
				"*.mozaws.net",
			},
			Icon: svgMozilla(),
		},
		{
			Key:         "brave",
			DisplayName: "Brave",
			Description: "Brave browser services: updates, sync, rewards, search (not your browsing)",
			Patterns: []string{
				"*.brave.com",
				"*.brave.software",
				"*.bravesoftware.com",
			},
			Icon: svgBrave(),
		},
		{
			Key:         "aparat",
			DisplayName: "Aparat",
			Description: "Aparat video site (Iran)",
			Patterns: []string{
				"*.aparat.com",
				"*.aparat.cam",
			},
			Icon: svgAparat(),
		},
		{
			Key:         "digikala",
			DisplayName: "Digikala",
			Description: "Digikala marketplace (Iran)",
			Patterns: []string{
				"*.digikala.com",
				"*.dkstatics-public.digikala.com",
			},
			Icon: svgDigikala(),
		},
		{
			Key:         "snapp",
			DisplayName: "Snapp",
			Description: "Snapp ride-hailing and SnappFood (Iran)",
			Patterns: []string{
				"*.snapp.ir",
				"*.snapp.taxi",
				"*.snappfood.ir",
				"*.snapp.express",
			},
			Icon: svgSnapp(),
		},
		{
			Key:         "tapsi",
			DisplayName: "Tapsi",
			Description: "Tapsi ride-hailing app/web (Iran)",
			Patterns: []string{
				"*.tapsi.ir",
				"*.tapsi.cab",
			},
			Icon: svgBranded("T", "#ff6a13", "#c2410c", "#ffffff"),
		},
		{
			Key:         "divar",
			DisplayName: "Divar",
			Description: "Divar classifieds (Iran)",
			Patterns: []string{
				"*.divar.ir",
				"*.divarcdn.com",
			},
			Icon: svgDivar(),
		},
		{
			Key:         "cloudflare",
			DisplayName: "Cloudflare",
			Description: "Cloudflare's own products: dashboard + API, WARP client, Zero Trust / Access, 1.1.1.1 DNS. Not the CDN: sites behind Cloudflare, Workers and Pages (cloudflare.net, workers.dev, pages.dev) stay with their owners",
			Patterns: []string{
				"*.cloudflare.com",
				"*.cloudflareclient.com",
				"*.cloudflareaccess.com",
				"*.cloudflare-gateway.com",
				"*.cloudflare-dns.com",
				"one.one.one.one",
				"*.cloudflarestatus.com",
			},
			Icon: svgCloudflare(),
		},
		{
			Key:         "telemetry-common",
			DisplayName: "Common telemetry / analytics",
			Description: "Sentry, Mixpanel, Segment, Amplitude, Datadog browser",
			Patterns: []string{
				"*.sentry.io",
				"*.ingest.sentry.io",
				"*.mixpanel.com",
				"*.segment.io",
				"*.segment.com",
				"*.amplitude.com",
				"*.datadoghq.com",
				"*.datadoghq.eu",
				"*.browser-intake-datadoghq.com",
				"*.statsig.com",
				"*.statsigapi.net",
				"*.featuregates.org",
				"*.launchdarkly.com",
				"*.posthog.com",
			},
			Icon: svgTelemetry(),
		},
		// Last on purpose: GroupForKey attributes a host to the first group
		// that claims it, and this group's *.microsoft.com / *.azureedge.net /
		// *.windows.net wildcards would otherwise swallow the .NET, VS Code
		// and telemetry groups' hosts on the usage dashboard.
		{
			Key:         "microsoft",
			DisplayName: "Microsoft (all)",
			Description: "Microsoft 365 (Outlook/Teams/SharePoint/OneDrive), Entra/Azure AD sign-in, Azure, Windows Update, Bing, MSN, Xbox, LinkedIn + the shared Microsoft CDNs/auth backends they call. GitHub, GitHub Copilot, VS Code and NuGet have their own groups and are not included.",
			Patterns: []string{
				// Corporate + the new consolidated .microsoft TLD
				// (*.cloud.microsoft, *.static.microsoft,
				// *.usercontent.microsoft, *.mx.microsoft — the domains M365
				// is being migrated onto).
				"*.microsoft.com",
				"*.microsoft.net",
				"*.microsoft",
				"*.s-microsoft.com",
				"*.microsoftusercontent.com",
				"*.microsoftpersonalcontent.com",
				"*.microsoftcloud.com",
				"*.msft.net",
				// Microsoft's .ms shorteners / asset hosts.
				"*.aka.ms",
				"*.sfx.ms",
				"*.gfx.ms",
				"*.svc.ms",
				"*.onestore.ms",
				"*.1drv.ms",
				"*.task.ms",
				"*.clarity.ms",
				"*.devtunnels.ms",
				"*.whiteboard.ms",
				"*.jwt.ms",
				// Identity: Entra ID / Azure AD sign-in, MSA, ADFS assets.
				// Blocking these logs the user out of everything, so they
				// belong with the vendor rather than in a product group.
				"*.microsoftonline.com",
				"*.microsoftonline-p.com",
				"*.microsoftonline-p.net",
				"*.microsoftazuread-sso.com",
				"*.msauth.net",
				"*.msauthimages.net",
				"*.msftauth.net",
				"*.msftauthimages.net",
				"*.msidentity.com",
				"*.msftidentity.com",
				"*.phonefactor.net",
				"*.b2clogin.com",
				"*.onmicrosoft.com",
				"*.msocsp.com",
				"*.passport.net",
				// Microsoft 365 / Office.
				"*.office.com",
				"*.office.net",
				"*.office365.com",
				"*.microsoft365.com",
				"*.sharepoint.com",
				"*.sharepointonline.com",
				"*.onedrive.com",
				"*.onenote.com",
				"*.onenote.net",
				"*.msocdn.com",
				"*.outlook.com",
				"*.outlookmobile.com",
				"*.acompli.net",
				"*.yammer.com",
				"*.yammerusercontent.com",
				"*.assets-yammer.com",
				"*.sway.com",
				"*.sway-cdn.com",
				"*.sway-extensions.com",
				"*.aadrm.com",
				"*.azurerms.com",
				"*.oaspapps.com",
				"*.microsoftstream.com",
				// Teams / Skype.
				"*.skype.com",
				"*.skypeassets.com",
				"*.skypeforbusiness.com",
				"*.sfbassets.com",
				"*.lync.com",
				// Consumer accounts / mail / news.
				"*.live.com",
				"*.live.net",
				"*.hotmail.com",
				"*.msn.com",
				"*.s-msn.com",
				"*.microsoftstart.com",
				"*.skydrive.com",
				// Azure. *.windows.net covers login.windows.net,
				// graph.windows.net and *.blob.core.windows.net — broad by
				// design, same trade-off as Google's *.appspot.com.
				"*.azure.com",
				"*.azure.net",
				"*.windows.net",
				"*.windowsazure.com",
				"*.azureedge.net",
				"*.azurefd.net",
				"*.azurewebsites.net",
				"*.azure-api.net",
				"*.azure-apim.net",
				"*.azurecr.io",
				"*.azuresynapse.net",
				"*.azure-automation.net",
				"*.azurecontainer.io",
				"*.azmk8s.io",
				"*.azconfig.io",
				"*.cloudapp.net",
				"*.trafficmanager.net",
				"*.azure-dns.com",
				"*.azure-dns.net",
				"*.azure-dns.org",
				"*.azure-dns.info",
				"*.signalr.net",
				"*.applicationinsights.io",
				"*.loganalytics.io",
				"*.msappproxy.net",
				"*.cloudappsecurity.com",
				"*.botframework.com",
				// Power Platform / Dynamics.
				"*.powerbi.com",
				"*.powerapps.com",
				"*.powerautomate.com",
				"*.powerplatform.com",
				"*.powerappsportals.com",
				"*.dynamics.com",
				// Windows: update, connectivity checks, Edge/AFD CDNs.
				"*.windows.com",
				"*.windowsupdate.com",
				"*.windowsphone.com",
				"*.msftconnecttest.com",
				"*.msftncsi.com",
				"*.msecnd.net",
				"*.msecn.net",
				"*.msedge.net",
				"*.a-msedge.net",
				"*.b-msedge.net",
				"*.t-msedge.net",
				"*.dc-msedge.net",
				"*.spo-msedge.net",
				"*.nelreports.net",
				"*.aspnetcdn.com",
				"*.msftstatic.com",
				"*.footprintdns.com",
				"*.microsoftedgeinsider.com",
				// Bing / Maps / translation.
				"*.bing.com",
				"*.bing.net",
				"*.bingapis.com",
				"*.virtualearth.net",
				"*.microsofttranslator.com",
				// Dev tooling that isn't already its own group. The
				// *.visualstudio.com wildcard stays because Azure DevOps org
				// URLs live under it; the VS Code-only hosts moved to the
				// vscode group, which sits earlier so it wins attribution for
				// the specific names it lists.
				"*.visualstudio.com",
				"*.powershellgallery.com",
				"*.appcenter.ms",
				"*.sysinternals.com",
				// Xbox / game studios (Mojang, Activision Blizzard, King).
				"*.xbox.com",
				"*.xboxlive.com",
				"*.xboxservices.com",
				"*.gamepass.com",
				"*.minecraft.net",
				"*.minecraftservices.com",
				"*.mojang.com",
				"*.halowaypoint.com",
				"*.forzamotorsport.net",
				"*.playfab.com",
				"*.playfabapi.com",
				"*.battle.net",
				"*.blizzard.com",
				"*.activision.com",
				"*.demonware.net",
				"*.king.com",
				// LinkedIn (Microsoft-owned).
				"*.linkedin.com",
				"*.licdn.com",
				"*.lnkd.in",
				// Telemetry / ads (Microsoft-owned: Xandr née AppNexus).
				"*.msads.net",
				"*.adnxs.com",
				"*.adnxs.net",
				"*.xandr.com",
			},
			Icon: svgMicrosoft(),
		},
	}
}

// FindByKey returns the group with the given key, or nil.
func FindByKey(key string) *Group {
	for i, g := range KnownGroups() {
		if g.Key == key {
			list := KnownGroups()
			return &list[i]
		}
	}
	return nil
}

// svgBranded returns an inline SVG with the given initials over a
// rounded square in the brand colour: a diagonal gradient from fill toward
// accent, a soft highlight on the top half and a hairline inner edge, so a
// letter badge sits beside the drawn logos instead of looking like a
// placeholder. The font shrinks with the initials' length so "PHP" fits as
// well as "A". Same shape as the app icon fallback.
func svgBranded(initials, fill, accent, text string) string {
	size := "30"
	switch n := len([]rune(initials)); {
	case n == 2:
		size = "24"
	case n >= 3:
		size = "18"
	}
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1">` +
		`<stop offset="0" stop-color="` + fill + `"/><stop offset="1" stop-color="` + accent + `"/></linearGradient>` +
		`<linearGradient id="h" x1="0" y1="0" x2="0" y2="1">` +
		`<stop offset="0" stop-color="#ffffff" stop-opacity="0.28"/><stop offset="1" stop-color="#ffffff" stop-opacity="0"/></linearGradient></defs>` +
		`<rect x="2" y="2" width="60" height="60" rx="15" ry="15" fill="url(#g)"/>` +
		`<path d="M17 2h30a15 15 0 0 1 15 15v9H2v-9A15 15 0 0 1 17 2z" fill="url(#h)"/>` +
		`<rect x="2.75" y="2.75" width="58.5" height="58.5" rx="14.25" ry="14.25" fill="none" stroke="#ffffff" stroke-opacity="0.18" stroke-width="1.5"/>` +
		`<text x="32" y="32" dy="0.35em" font-family="-apple-system,Helvetica Neue,Helvetica,Arial,sans-serif" font-size="` + size + `" font-weight="700" letter-spacing="-0.5" ` +
		`text-anchor="middle" fill="` + text + `">` + initials + `</text></svg>`
}

// The icon builders below produce recognizable brand glyphs framed in the
// same rounded-square badge as svgBranded, so all groups stay visually
// consistent. Any of them can be overridden by dropping a real
// icons/<key>.svg|.png|.ico file (see LoadIcon).

// svgGoogle: white badge with the four-colour Google "G" (48x48 source
// paths, translated to centre inside the 64x64 badge).
func svgGoogle() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#ffffff" stroke="#dadce0" stroke-width="1.5"/>` +
		`<g transform="translate(8,8)">` +
		`<path fill="#4285F4" d="M45.12 24.5c0-1.56-.14-3.06-.4-4.5H24v8.51h11.84c-.51 2.75-2.06 5.08-4.39 6.64v5.52h7.11c4.16-3.83 6.56-9.47 6.56-16.17z"/>` +
		`<path fill="#34A853" d="M24 46c5.94 0 10.92-1.97 14.56-5.33l-7.11-5.52c-1.97 1.32-4.49 2.1-7.45 2.1-5.73 0-10.58-3.87-12.31-9.07H4.34v5.7C7.96 41.07 15.4 46 24 46z"/>` +
		`<path fill="#FBBC05" d="M11.69 28.18C11.25 26.86 11 25.45 11 24s.25-2.86.69-4.18v-5.7H4.34C2.85 17.09 2 20.45 2 24s.85 6.91 2.34 9.88l7.35-5.7z"/>` +
		`<path fill="#EA4335" d="M24 10.75c3.23 0 6.13 1.11 8.41 3.29l6.31-6.31C34.91 4.18 29.93 2 24 2 15.4 2 7.96 6.93 4.34 14.12l7.35 5.7c1.73-5.2 6.58-9.07 12.31-9.07z"/>` +
		`</g></svg>`
}

// svgMicrosoft: white badge with the four-colour Microsoft squares.
func svgMicrosoft() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#ffffff" stroke="#dadce0" stroke-width="1.5"/>` +
		`<rect x="15" y="15" width="15" height="15" fill="#f25022"/>` +
		`<rect x="34" y="15" width="15" height="15" fill="#7fba00"/>` +
		`<rect x="15" y="34" width="15" height="15" fill="#00a4ef"/>` +
		`<rect x="34" y="34" width="15" height="15" fill="#ffb900"/></svg>`
}

// svgYouTube: red badge with a white play triangle.
func svgYouTube() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#ff0000"/>` +
		`<path d="M25 21 L46 32 L25 43 Z" fill="#ffffff"/></svg>`
}

// svgSpotify: green badge with the three black "sound" arcs.
func svgSpotify() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#1db954"/>` +
		`<g fill="none" stroke="#0d1b12" stroke-linecap="round">` +
		`<path d="M17 25c11-3.5 22-2 30 2.4" stroke-width="5"/>` +
		`<path d="M18.5 34c9-2.5 18.5-1 25 2.3" stroke-width="4"/>` +
		`<path d="M20 42.5c7.5-2 14.5-1 20 1.4" stroke-width="3"/></g></svg>`
}

// svgSoundCloud: orange badge with a white waveform.
// svgPandora: blue badge with the white wordmark "P".
func svgPandora() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#3668ff"/>` +
		`<path fill="#ffffff" d="M20 14h13c7.7 0 12.5 4.6 12.5 11.6S40.7 37.4 33 37.4h-4.6V50H20V14z` +
		`m8.4 7v9.4h3.7c3 0 4.8-1.7 4.8-4.7s-1.8-4.7-4.8-4.7h-3.7z"/></svg>`
}

// svgAirbnb: white badge with the coral bélo mark — a rounded loop over a
// splayed base, drawn as one stroked path rather than the official glyph.
func svgAirbnb() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#ffffff" stroke="#e6e6e6" stroke-width="1.5"/>` +
		`<path fill="none" stroke="#ff5a5f" stroke-width="4.5" stroke-linecap="round" stroke-linejoin="round" ` +
		`d="M32 15c-3 6-6.6 12.3-9.6 17.6-2.6 4.5-4.4 7.7-4.4 10.4a7 7 0 0 0 12.1 4.8L32 46l1.9 1.8A7 7 0 0 0 46 43` +
		`c0-2.7-1.8-5.9-4.4-10.4C38.6 27.3 35 21 32 15z"/></svg>`
}

func svgSoundCloud() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#ff5500"/>` +
		`<g fill="#ffffff">` +
		`<rect x="15" y="29" width="4" height="11" rx="2"/>` +
		`<rect x="23" y="23" width="4" height="17" rx="2"/>` +
		`<rect x="31" y="19" width="4" height="21" rx="2"/>` +
		`<rect x="39" y="25" width="4" height="15" rx="2"/>` +
		`<rect x="47" y="31" width="4" height="9" rx="2"/></g></svg>`
}

// svgJetBrains: gradient badge with the "JB" wordmark and underline.
func svgJetBrains() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<defs><linearGradient id="jb" x1="0" y1="64" x2="64" y2="0">` +
		`<stop offset="0" stop-color="#fe315d"/>` +
		`<stop offset="0.55" stop-color="#f97a12"/>` +
		`<stop offset="1" stop-color="#b24cf0"/></linearGradient></defs>` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="url(#jb)"/>` +
		`<text x="32" y="34" font-family="Helvetica,Arial,sans-serif" font-size="19" font-weight="800" ` +
		`text-anchor="middle" fill="#ffffff">JB</text>` +
		`<rect x="18" y="44" width="20" height="4" rx="1" fill="#ffffff"/></svg>`
}

// svgGitHub: dark badge with the Octocat mark in white (16x16 source path
// scaled 2x and centred in the 64x64 viewBox).
func svgGitHub() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#181717"/>` +
		`<path transform="translate(16,16) scale(2)" fill="#ffffff" fill-rule="evenodd" d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z"/></svg>`
}

// svgDocker: blue badge with the iconic container-stack on a whale shape.
func svgDocker() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#0db7ed"/>` +
		`<g fill="#ffffff">` +
		// top row (2 containers)
		`<rect x="22" y="20" width="8" height="8" rx="1"/>` +
		`<rect x="32" y="20" width="8" height="8" rx="1"/>` +
		// middle row (3 containers)
		`<rect x="12" y="30" width="8" height="8" rx="1"/>` +
		`<rect x="22" y="30" width="8" height="8" rx="1"/>` +
		`<rect x="32" y="30" width="8" height="8" rx="1"/>` +
		`<rect x="42" y="30" width="8" height="8" rx="1"/>` +
		// whale body curve underneath
		`<path d="M10 42 C 14 50 22 52 32 52 C 42 52 50 50 54 42 L 54 44 C 50 52 42 54 32 54 C 22 54 14 52 10 44 Z"/>` +
		`</g></svg>`
}

// svgHomebrew: amber badge with a beer-mug glyph (foam + body + handle).
func svgHomebrew() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#fbb040"/>` +
		`<g fill="#ffffff">` +
		// foam (three rounded blobs on top)
		`<circle cx="22" cy="18" r="4"/>` +
		`<circle cx="30" cy="16" r="5"/>` +
		`<circle cx="38" cy="18" r="4"/>` +
		// mug body
		`<rect x="18" y="22" width="22" height="28" rx="2"/>` +
		// handle
		`<path d="M40 28 h 4 a 6 6 0 0 1 0 12 h -4 v -3 h 4 a 3 3 0 0 0 0 -6 h -4 z"/>` +
		`</g>` +
		// darker amber stripes inside the mug to read as liquid
		`<g fill="#a06b00" opacity="0.35">` +
		`<rect x="20" y="32" width="18" height="2"/>` +
		`<rect x="20" y="38" width="18" height="2"/>` +
		`<rect x="20" y="44" width="18" height="2"/>` +
		`</g></svg>`
}

// svgPython: navy badge with the two interlocking python bodies (blue on
// top-left, yellow on bottom-right) and their eye dots.
func svgPython() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#2b3d4f"/>` +
		// upper-left snake (blue)
		`<path fill="#3776ab" d="M31.8 11c-4.4 0-8 1.6-8 5.4v4.4h8.4v1.5H18.6c-3.6 0-6.6 2.6-6.6 8.1s3 8.2 6.6 8.2h3.3v-5.3c0-3.9 3.3-7 7.2-7h9.6c3.2 0 5.8-2.6 5.8-5.8v-4.1C44.5 12.6 40.9 11 36.5 11h-4.7zm-4.5 3.6a1.9 1.9 0 1 1 0 3.8 1.9 1.9 0 0 1 0-3.8z"/>` +
		// lower-right snake (yellow)
		`<path fill="#ffd43b" d="M32.2 53c4.4 0 8-1.6 8-5.4v-4.4h-8.4v-1.5h13.6c3.6 0 6.6-2.6 6.6-8.1s-3-8.2-6.6-8.2h-3.3v5.3c0 3.9-3.3 7-7.2 7h-9.6c-3.2 0-5.8 2.6-5.8 5.8v4.1C19.5 51.4 23.1 53 27.5 53h4.7zm4.5-3.6a1.9 1.9 0 1 1 0-3.8 1.9 1.9 0 0 1 0 3.8z"/>` +
		`</svg>`
}

// svgGo: cyan badge with the Go "GO" wordmark and the gopher's speed lines.
func svgGo() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#00add8"/>` +
		// speed lines to the left of the wordmark
		`<g fill="#ffffff" opacity="0.85">` +
		`<rect x="8" y="24" width="10" height="3" rx="1.5"/>` +
		`<rect x="6" y="31" width="12" height="3" rx="1.5"/>` +
		`<rect x="9" y="38" width="9" height="3" rx="1.5"/>` +
		`</g>` +
		`<text x="38" y="41" font-family="Helvetica,Arial,sans-serif" font-size="26" font-weight="800" ` +
		`text-anchor="middle" fill="#ffffff">GO</text></svg>`
}

// svgNpm: npm red badge with the white lowercase "npm" wordmark on a
// white box, matching the registry's block logo.
func svgNpm() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#cb3837"/>` +
		`<rect x="10" y="22" width="44" height="20" fill="#ffffff"/>` +
		// three glyph columns cut out of the white box in npm red
		`<g fill="#cb3837">` +
		`<rect x="13" y="25" width="3" height="17"/>` +
		`<rect x="19" y="25" width="3" height="14"/>` +
		`<rect x="25" y="25" width="3" height="17"/>` +
		`<rect x="31" y="25" width="3" height="14"/>` +
		`<rect x="37" y="25" width="3" height="17"/>` +
		`<rect x="43" y="25" width="3" height="14"/>` +
		`<rect x="49" y="25" width="2" height="14"/>` +
		`</g></svg>`
}

// svgRust: dark badge with the Rust gear ring and the "R" in the centre.
func svgRust() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#1c1917"/>` +
		// gear teeth
		`<g fill="#dea584">` +
		`<rect x="30" y="8" width="4" height="6" rx="1"/>` +
		`<rect x="30" y="50" width="4" height="6" rx="1"/>` +
		`<rect x="8" y="30" width="6" height="4" rx="1"/>` +
		`<rect x="50" y="30" width="6" height="4" rx="1"/>` +
		`<rect x="14" y="14" width="4" height="6" rx="1" transform="rotate(-45 16 17)"/>` +
		`<rect x="46" y="14" width="4" height="6" rx="1" transform="rotate(45 48 17)"/>` +
		`<rect x="14" y="44" width="4" height="6" rx="1" transform="rotate(45 16 47)"/>` +
		`<rect x="46" y="44" width="4" height="6" rx="1" transform="rotate(-45 48 47)"/>` +
		`</g>` +
		`<circle cx="32" cy="32" r="17" fill="none" stroke="#dea584" stroke-width="3"/>` +
		`<text x="32" y="40" font-family="Helvetica,Arial,sans-serif" font-size="20" font-weight="800" ` +
		`text-anchor="middle" fill="#dea584">R</text></svg>`
}

// svgX: black badge with the white X wordmark (post-rebrand Twitter logo).
func svgX() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#000000"/>` +
		`<path fill="#ffffff" d="M38.7 17h5.6L32.1 31.1 46.5 47h-11.3l-8.8-10.5L16.1 47H10.5l13.1-15.1L9.8 17h11.6l8 9.6L38.7 17zm-2 26.6h3.1L21.4 20.2H18.1l18.6 23.4z"/>` +
		`</svg>`
}

// svgGrok: black badge with the angular xAI/Grok slash mark in white.
func svgGrok() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#000000"/>` +
		`<g fill="#ffffff">` +
		`<path d="M18 46 L33 26 L37.5 31.5 L24 46 Z"/>` +
		`<path d="M30 22 L44 22 L44 46 L38 46 L38 31 L34.5 27 Z"/>` +
		`<rect x="38" y="40" width="6" height="6"/>` +
		`</g></svg>`
}

// svgTelegram: light-blue badge with a white paper-plane glyph.
func svgTelegram() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<defs><linearGradient id="tg" x1="0" y1="0" x2="0" y2="64" gradientUnits="userSpaceOnUse">` +
		`<stop offset="0" stop-color="#37bbfe"/>` +
		`<stop offset="1" stop-color="#007dbb"/></linearGradient></defs>` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="url(#tg)"/>` +
		// paper plane body
		`<path fill="#ffffff" d="M14 31 L50 17 L44 47 L33 39 L28 46 L26 38 Z"/>` +
		// inner fold (darker crease)
		`<path fill="#c8daea" d="M26 38 L44 22 L33 39 Z"/>` +
		`</svg>`
}

// svgMeta: gradient badge with the Meta infinity-loop mark in white.
func svgMeta() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<defs><linearGradient id="meta" x1="0" y1="64" x2="64" y2="0" gradientUnits="userSpaceOnUse">` +
		`<stop offset="0" stop-color="#0064e1"/>` +
		`<stop offset="0.5" stop-color="#7b2cd6"/>` +
		`<stop offset="1" stop-color="#f02849"/></linearGradient></defs>` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="url(#meta)"/>` +
		`<path fill="none" stroke="#ffffff" stroke-width="5" stroke-linecap="round" ` +
		`d="M14 40 C 14 26 22 22 28 28 C 32 32 36 38 42 38 C 50 38 52 30 50 25 C 48 21 42 21 38 26 C 32 33 28 41 22 41 C 16 41 14 36 14 40 Z"/>` +
		`</svg>`
}

// svgNotion: white badge with the black Notion "N" (angular serif N with
// the diagonal stroke, framed like the app icon).
func svgNotion() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#ffffff" stroke="#e6e6e6" stroke-width="1.5"/>` +
		`<g fill="#000000">` +
		// left vertical stem
		`<rect x="19" y="17" width="6" height="30"/>` +
		// right vertical stem
		`<rect x="39" y="17" width="6" height="30"/>` +
		// diagonal connecting the two stems
		`<path d="M19 17 L27 17 L45 41 L45 47 L37 47 L19 23 Z"/>` +
		`</g></svg>`
}

// svgFigma: white badge with the five-shape Figma mark (38x57 source
// paths, scaled and centred inside the 64x64 badge).
func svgFigma() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#ffffff" stroke="#e6e6e6" stroke-width="1.5"/>` +
		`<g transform="translate(18.7,12) scale(0.7)">` +
		// mid-right circle
		`<path fill="#1abcfe" d="M19 28.5a9.5 9.5 0 1 1 19 0 9.5 9.5 0 0 1-19 0z"/>` +
		// bottom-left
		`<path fill="#0acf83" d="M0 47.5A9.5 9.5 0 0 1 9.5 38H19v9.5a9.5 9.5 0 1 1-19 0z"/>` +
		// top-right
		`<path fill="#ff7262" d="M19 0v19h9.5a9.5 9.5 0 1 0 0-19H19z"/>` +
		// top-left
		`<path fill="#f24e1e" d="M0 9.5A9.5 9.5 0 0 0 9.5 19H19V0H9.5A9.5 9.5 0 0 0 0 9.5z"/>` +
		// mid-left
		`<path fill="#a259ff" d="M0 28.5A9.5 9.5 0 0 0 9.5 38H19V19H9.5A9.5 9.5 0 0 0 0 28.5z"/>` +
		`</g></svg>`
}

// svgAtlassian: the Atlassian double-chevron "A" mark (24x24 source path,
// scaled and centred inside the 64x64 badge).
func svgAtlassian() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#ffffff" stroke="#dfe1e6" stroke-width="1.5"/>` +
		`<g transform="translate(12,12) scale(1.6667)">` +
		`<path fill="#2684FF" d="M7.12 11.084a.593.593 0 0 0-1.005.104L.06 23.293a.61.61 0 0 0 .546.882h8.435a.588.588 0 0 0 .546-.336c1.815-3.75.716-9.451-2.467-12.755z"/>` +
		`<path fill="#0052CC" d="M11.434.284a13.7 13.7 0 0 0-.799 13.541l4.078 8.15a.61.61 0 0 0 .546.338h8.435a.61.61 0 0 0 .546-.882S12.49.775 12.45.696a.583.583 0 0 0-1.015-.412z"/>` +
		`</g></svg>`
}

// svgVSCode: the VS Code folded-ribbon mark (24x24 source path, scaled
// and centred inside the 64x64 badge).
func svgVSCode() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#ffffff" stroke="#dfe1e6" stroke-width="1.5"/>` +
		`<g transform="translate(12,12) scale(1.6667)">` +
		`<path fill="#0098FF" d="M23.15 2.587 18.21.21a1.494 1.494 0 0 0-1.705.29l-9.46 8.63-4.12-3.128a.999.999 0 0 0-1.276.057L.327 7.261a1 1 0 0 0-.001 1.479L3.899 12 .326 15.26a1 1 0 0 0 .001 1.479L1.65 17.94a.999.999 0 0 0 1.276.057l4.12-3.128 9.46 8.63a1.492 1.492 0 0 0 1.704.29l4.942-2.377A1.5 1.5 0 0 0 24 20.06V3.939a1.5 1.5 0 0 0-.85-1.352zm-5.146 14.861L10.826 12l7.178-5.448v10.896z"/>` +
		`</g></svg>`
}

// svgApple: near-black badge with the white Apple mark (24x24 source path,
// scaled and centred inside the 64x64 badge).
func svgApple() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#111111" stroke="#3a3a3c" stroke-width="1.5"/>` +
		`<g transform="translate(14,14) scale(1.5)" fill="#ffffff">` +
		// body
		`<path d="M12.152 6.896c-.948 0-2.415-1.078-3.96-1.04-2.04.027-3.91 1.183-4.961 3.014-2.117 3.675-.546 9.103 1.519 12.09 1.013 1.454 2.208 3.09 3.792 3.039 1.52-.065 2.09-.987 3.935-.987 1.831 0 2.35.987 3.96.948 1.637-.026 2.676-1.48 3.676-2.948 1.156-1.688 1.636-3.325 1.662-3.415-.039-.013-3.182-1.221-3.22-4.857-.026-3.04 2.48-4.494 2.597-4.559-1.429-2.09-3.623-2.324-4.39-2.376-2-.156-3.675 1.088-4.61 1.088z"/>` +
		// leaf
		`<path d="M15.53 3.83c.843-1.012 1.4-2.427 1.245-3.83-1.207.052-2.662.805-3.532 1.818-.78.896-1.454 2.338-1.273 3.714 1.338.104 2.715-.688 3.559-1.701z"/>` +
		`</g></svg>`
}

// svgSony: black badge with the white "SONY" wordmark (the brand has no
// glyph mark) over the PlayStation-blue underline.
func svgSony() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#000000" stroke="#3a3a3c" stroke-width="1.5"/>` +
		`<text x="32" y="35" font-family="Helvetica,Arial,sans-serif" font-size="14" font-weight="700" ` +
		`letter-spacing="1.5" text-anchor="middle" fill="#ffffff">SONY</text>` +
		`<rect x="17" y="41" width="30" height="3" rx="1.5" fill="#0070d1"/></svg>`
}

// svgAndroidStudio: dark navy badge with the green Android bugdroid head.
func svgAndroidStudio() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#073042"/>` +
		`<g stroke="#3ddc84" stroke-width="2.5" stroke-linecap="round">` +
		// antennae
		`<line x1="24" y1="18" x2="27" y2="26"/>` +
		`<line x1="40" y1="18" x2="37" y2="26"/>` +
		`</g>` +
		// head (top half-circle + flat bottom)
		`<path fill="#3ddc84" d="M16 32 A 16 16 0 0 1 48 32 L 48 44 L 16 44 Z"/>` +
		// eyes
		`<circle cx="25" cy="34" r="2" fill="#073042"/>` +
		`<circle cx="39" cy="34" r="2" fill="#073042"/>` +
		// arms (short stubs on the sides)
		`<rect x="10" y="34" width="4" height="10" rx="2" fill="#3ddc84"/>` +
		`<rect x="50" y="34" width="4" height="10" rx="2" fill="#3ddc84"/>` +
		// legs
		`<rect x="22" y="46" width="4" height="8" rx="2" fill="#3ddc84"/>` +
		`<rect x="38" y="46" width="4" height="8" rx="2" fill="#3ddc84"/>` +
		`</svg>`
}

// GoogleMeetMediaRanges is what Google documents as Meet's media server
// ranges (support.google.com/a/answer/1279090). Shared by the google-meet
// group and the daemon's check for Meet media outside it.
var GoogleMeetMediaRanges = []string{
	"74.125.247.128/32",
	"74.125.250.0/24",
	"142.250.82.0/24",
}

// TeamsRelayPatterns are the names of Microsoft Teams' media relays
// (Transport Relays). Teams moved them from relay.teams.microsoft.com to
// relay.teams.cloud.microsoft; both are in use.
var TeamsRelayPatterns = []string{
	"*.relay.teams.microsoft.com",
	"*.relay.teams.cloud.microsoft",
}

// TeamsMediaRanges is what Microsoft publishes as Teams media ranges
// (Microsoft 365 endpoints, ID 11).
var TeamsMediaRanges = []string{
	"52.112.0.0/14",
	"52.122.0.0/15",
}

// GoogleMeetMediaPort reports whether port is one Meet sends media to:
// Google's STUN/TURN ports 19302-19309, and 3478.
func GoogleMeetMediaPort(port int) bool {
	return port == 3478 || (port >= 19302 && port <= 19309)
}

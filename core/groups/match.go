package groups

import "github.com/ehsan/em-wall/core/rules"

// brandColors maps each group key to its brand accent color (hex), used to
// paint that group — and every domain belonging to it — consistently in
// the UI. Picked to be the recognisable brand hue while staying legible on
// the app's dark chart background (pure-black brands are lightened).
var brandColors = map[string]string{
	"anthropic":        "#d97757", // Claude orange
	"openai":           "#10a37f", // OpenAI green
	"google-ai":        "#4285f4", // Google blue
	"google":           "#ea4335", // Google red
	"google-meet":      "#00ac47", // Google Meet green
	"google-media":     "#00832d", // darker Meet green
	"teams-media":      "#5059c9", // Teams purple
	"microsoft":        "#00a4ef", // Microsoft blue (one of the four logo squares)
	"apple":            "#d2d2d7", // Apple silver (black brand, lightened for dark bg)
	"sony":             "#0070d1", // PlayStation blue (Sony's own wordmark is black)
	"github-copilot":   "#8957e5", // Copilot purple
	"cursor":           "#b6b6c2", // Cursor neutral (black brand, lightened for dark bg)
	"perplexity":       "#22b8cd", // Perplexity teal
	"huggingface":      "#ffd21e", // HF yellow
	"mistral":          "#ff7000", // Mistral orange
	"kimi":             "#1783ff", // Kimi blue (black brand, accent used for dark bg)
	"grok":             "#e7e9ea", // xAI / Grok near-white
	"x":                "#1d9bf0", // X blue
	"telegram":         "#229ed9", // Telegram blue
	"meta":             "#0866ff", // Meta blue
	"youtube":          "#ff0000", // YouTube red
	"spotify":          "#1db954", // Spotify green
	"soundcloud":       "#ff5500", // SoundCloud orange
	"pandora":          "#3668ff", // Pandora blue
	"airbnb":           "#ff5a5f", // Airbnb coral
	"booking":          "#0071c2", // Booking.com blue (lightened from #003580 for dark bg)
	"jetbrains":        "#ff318c", // JetBrains magenta
	"vscode":           "#0098ff", // VS Code blue
	"github":           "#e6edf3", // GitHub near-white
	"docker":           "#2496ed", // Docker blue
	"homebrew":         "#fbb040", // Homebrew amber
	"python":           "#3776ab", // Python blue
	"golang":           "#00add8", // Go cyan
	"maven":            "#c71a36", // Maven red
	"npm":              "#cb3837", // npm red
	"rust":             "#dea584", // Rust tan (black brand, lightened for dark bg)
	"ruby":             "#cc342d", // Ruby red
	"dotnet":           "#a67bff", // .NET purple (lightened from #512bd4 for dark bg)
	"php":              "#777bb4", // PHP indigo
	"hashicorp":        "#a77bff", // Terraform purple (lightened for dark bg)
	"android-studio":   "#3ddc84", // Android green
	"telemetry-common": "#6c5ce7", // generic telemetry purple
	"netflix":          "#e50914", // Netflix red
	"twitch":           "#9146ff", // Twitch purple
	"amazon":           "#ff9900", // Amazon orange
	"reddit":           "#ff4500", // Reddit orange-red
	"tiktok":           "#25f4ee", // TikTok cyan (black brand, accent used for dark bg)
	"discord":          "#5865f2", // Discord blurple
	"slack":            "#e01e5a", // Slack aubergine-pink
	"zoom":             "#2d8cff", // Zoom blue
	"dropbox":          "#0061ff", // Dropbox blue
	"steam":            "#66c0f4", // Steam light blue (navy brand, lightened for dark bg)
	"snapchat":         "#fffc00",
	"pinterest":        "#e60023",
	"signal":           "#3a76f0",
	"viber":            "#7360f2",
	"wechat":           "#07c160",
	"deezer":           "#a238ff",
	"tidal":            "#e6e6e6",
	"disney-plus":      "#2b8bff",
	"max":              "#4f6bff",
	"hulu":             "#1ce783",
	"vimeo":            "#1ab7ea",
	"epic-games":       "#d6d6d6",
	"riot-games":       "#eb0029",
	"roblox":           "#e2e2e2",
	"wikipedia":        "#c8ccd1",
	"stackoverflow":    "#f48024",
	"canva":            "#00c4cc",
	"duolingo":         "#58cc02",
	"paypal":           "#009cde",
	"ebay":             "#0064d2",
	"aliexpress":       "#e43225",
	"proton":           "#8a6eff",
	"line":             "#06c755",
	"kakao":            "#fee500",
	"bluesky":          "#1185fe",
	"tumblr":           "#5a7bd8",
	"quora":            "#b92b27",
	"vk":               "#0077ff",
	"matrix":           "#0dbd8b",
	"substack":         "#ff6719",
	"patreon":          "#ff424d",
	"audible":          "#f8991c",
	"bandcamp":         "#1da0c3",
	"plex":             "#e5a00d",
	"paramount-plus":   "#0064ff",
	"peacock":          "#ffd200",
	"dailymotion":      "#5a6bff",
	"imdb":             "#f5c518",
	"kick":             "#53fc18",
	"box":              "#0061d5",
	"evernote":         "#00a82d",
	"todoist":          "#e44332",
	"asana":            "#f06a6a",
	"monday":           "#ff3d57",
	"clickup":          "#7b68ee",
	"airtable":         "#18bfff",
	"miro":             "#ffd02f",
	"linear":           "#5e6ad2",
	"obsidian":         "#a88bfa",
	"1password":        "#3b66bc",
	"bitwarden":        "#3c8dfc",
	"grammarly":        "#15c39a",
	"deepl":            "#4f8cff",
	"webex":            "#07c1e4",
	"teamviewer":       "#0e8ee9",
	"anydesk":          "#ef443b",
	"gitlab":           "#fc6d26",
	"postman":          "#ff6c37",
	"digitalocean":     "#0080ff",
	"replit":           "#f26207",
	"duckduckgo":       "#de5833",
	"deepseek":         "#4d6bfe",
	"midjourney":       "#e6e6e6",
	"character-ai":     "#9b9b9b",
	"poe":              "#a96bff",
	"elevenlabs":       "#e6e6e6",
	"suno":             "#f5f5f5",
	"openrouter":       "#94a3ff",
	"groq":             "#f55036",
	"ea":               "#ff4747",
	"ubisoft":          "#1f8fff",
	"nintendo":         "#e60012",
	"gog":              "#b67cf0",
	"chess":            "#81b64c",
	"etsy":             "#f1641e",
	"walmart":          "#ffc220",
	"temu":             "#fb7701",
	"shein":            "#e6e6e6",
	"binance":          "#f0b90b",
	"coinbase":         "#0052ff",
	"revolut":          "#e6e6e6",
	"wise":             "#9fe870",
	"uber":             "#e6e6e6",
	"expedia":          "#fddb32",
	"tripadvisor":      "#34e0a1",
	"nordvpn":          "#4687ff",
	"expressvpn":       "#da3940",
	"mullvad":          "#ffd524",
	"mozilla":          "#ff7139",
	"brave":            "#fb542b",
	"aparat":           "#ed145b",
	"digikala":         "#ef394e",
	"snapp":            "#00d170",
	"divar":            "#a62626",
	"cloudflare":       "#f38020",
	"tapsi":            "#ff6a13",
}

// BrandColor returns the group's brand color hex, or "" if the key has no
// assigned color (the UI falls back to a rotating palette).
func BrandColor(key string) string { return brandColors[key] }

// GroupForKey returns the first known group that owns key — a hostname or a
// destination IP string — matching each group's patterns via rules.MatchKey
// (`*.x.com` covers the apex and any subdomain; an IP/CIDR pattern covers a
// contained IP key). Groups are tried in KnownGroups order, so earlier (more
// specific product) groups win over broader ones. Returns ok=false when no
// group claims the key. This is what attributes IP-routed traffic (e.g.
// Telegram MTProto DC IPs) to its group on the usage dashboard.
func GroupForKey(key string) (gkey, display string, ok bool) {
	for _, g := range KnownGroups() {
		for _, pat := range g.Patterns {
			if rules.MatchKey(pat, key) {
				return g.Key, g.DisplayName, true
			}
		}
	}
	return "", "", false
}

// GroupForDomain is GroupForKey specialised to hostnames; kept for callers
// that only ever pass a DNS name.
func GroupForDomain(host string) (key, display string, ok bool) {
	return GroupForKey(host)
}

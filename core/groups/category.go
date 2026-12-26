package groups

// Categories bucket the curated registry for display. The quick-add bar in
// the UI renders one collapsible section per category instead of a single
// flat wall of ~40 cards, which stopped being scannable once the dev
// registries were added.
//
// Kept as a side table rather than a field on each Group literal so the
// registry entries stay focused on patterns; the DTO carries the resolved
// value to the frontend.
const (
	CategoryAI        = "AI"
	CategoryDev       = "Developer"
	CategoryPlatform  = "Platforms"
	CategorySocial    = "Social"
	CategoryMedia     = "Media"
	CategoryWork      = "Productivity"
	CategoryOther     = "Other"
	CategoryCustomKey = "Custom" // user-created groups; not in the table below
)

// CategoryOrder is the display order of the sections.
func CategoryOrder() []string {
	return []string{
		CategoryAI,
		CategoryDev,
		CategoryPlatform,
		CategorySocial,
		CategoryMedia,
		CategoryWork,
		CategoryOther,
	}
}

var categories = map[string]string{
	// AI products and coding assistants.
	"anthropic":      CategoryAI,
	"openai":         CategoryAI,
	"google-ai":      CategoryAI,
	"github-copilot": CategoryAI,
	"cursor":         CategoryAI,
	"perplexity":     CategoryAI,
	"huggingface":    CategoryAI,
	"mistral":        CategoryAI,
	"kimi":           CategoryAI,
	"grok":           CategoryAI,

	// Developer tooling: source hosts, package registries, toolchains.
	"github":         CategoryDev,
	"docker":         CategoryDev,
	"kubernetes":     CategoryDev,
	"homebrew":       CategoryDev,
	"jetbrains":      CategoryDev,
	"vscode":         CategoryDev,
	"android-studio": CategoryDev,
	"python":         CategoryDev,
	"golang":         CategoryDev,
	"maven":          CategoryDev,
	"npm":            CategoryDev,
	"rust":           CategoryDev,
	"ruby":           CategoryDev,
	"dotnet":         CategoryDev,
	"php":            CategoryDev,
	"hashicorp":      CategoryDev,

	// Whole-vendor surfaces — broad by design.
	"google":       CategoryPlatform,
	"google-meet":  CategoryPlatform,
	"google-media": CategoryPlatform,
	"teams-media":  CategoryPlatform,
	"webrtc":       CategoryPlatform,
	"microsoft":    CategoryPlatform,
	"apple":        CategoryPlatform,
	"sony":         CategoryPlatform,

	"x":        CategorySocial,
	"telegram": CategorySocial,
	"meta":     CategorySocial,

	"youtube":    CategoryMedia,
	"spotify":    CategoryMedia,
	"soundcloud": CategoryMedia,
	"pandora":    CategoryMedia,

	// Travel booking.
	"airbnb":  CategoryPlatform,
	"booking": CategoryPlatform,

	"notion":    CategoryWork,
	"figma":     CategoryWork,
	"atlassian": CategoryWork,
	"medium":    CategoryMedia,

	"netflix": CategoryMedia,
	"twitch":  CategoryMedia,
	"tiktok":  CategorySocial,
	"reddit":  CategorySocial,
	"discord": CategorySocial,
	"amazon":  CategoryPlatform,
	"steam":   CategoryPlatform,
	"slack":   CategoryWork,
	"zoom":    CategoryWork,
	"dropbox": CategoryWork,

	"snapchat":      CategorySocial,
	"pinterest":     CategorySocial,
	"signal":        CategorySocial,
	"viber":         CategorySocial,
	"wechat":        CategorySocial,
	"deezer":        CategoryMedia,
	"tidal":         CategoryMedia,
	"disney-plus":   CategoryMedia,
	"max":           CategoryMedia,
	"hulu":          CategoryMedia,
	"vimeo":         CategoryMedia,
	"epic-games":    CategoryPlatform,
	"riot-games":    CategoryPlatform,
	"roblox":        CategoryPlatform,
	"wikipedia":     CategoryMedia,
	"stackoverflow": CategoryDev,
	"canva":         CategoryWork,
	"duolingo":      CategoryOther,
	"paypal":        CategoryPlatform,
	"ebay":          CategoryPlatform,
	"aliexpress":    CategoryPlatform,
	"proton":        CategoryWork,

	// Third batch.
	"cloudflare":     CategoryPlatform,
	"line":           CategorySocial,
	"kakao":          CategorySocial,
	"bluesky":        CategorySocial,
	"tumblr":         CategorySocial,
	"quora":          CategorySocial,
	"vk":             CategorySocial,
	"matrix":         CategorySocial,
	"substack":       CategoryMedia,
	"patreon":        CategoryMedia,
	"audible":        CategoryMedia,
	"bandcamp":       CategoryMedia,
	"plex":           CategoryMedia,
	"paramount-plus": CategoryMedia,
	"peacock":        CategoryMedia,
	"dailymotion":    CategoryMedia,
	"imdb":           CategoryMedia,
	"kick":           CategoryMedia,
	"box":            CategoryWork,
	"evernote":       CategoryWork,
	"todoist":        CategoryWork,
	"asana":          CategoryWork,
	"monday":         CategoryWork,
	"clickup":        CategoryWork,
	"airtable":       CategoryWork,
	"miro":           CategoryWork,
	"linear":         CategoryWork,
	"obsidian":       CategoryWork,
	"1password":      CategoryWork,
	"bitwarden":      CategoryWork,
	"grammarly":      CategoryWork,
	"deepl":          CategoryWork,
	"webex":          CategoryWork,
	"teamviewer":     CategoryWork,
	"anydesk":        CategoryWork,
	"gitlab":         CategoryDev,
	"postman":        CategoryDev,
	"digitalocean":   CategoryDev,
	"replit":         CategoryDev,
	"duckduckgo":     CategoryOther,
	"deepseek":       CategoryAI,
	"midjourney":     CategoryAI,
	"character-ai":   CategoryAI,
	"poe":            CategoryAI,
	"elevenlabs":     CategoryAI,
	"suno":           CategoryAI,
	"openrouter":     CategoryAI,
	"groq":           CategoryAI,
	"ea":             CategoryPlatform,
	"ubisoft":        CategoryPlatform,
	"nintendo":       CategoryPlatform,
	"gog":            CategoryPlatform,
	"chess":          CategoryPlatform,
	"etsy":           CategoryPlatform,
	"walmart":        CategoryPlatform,
	"temu":           CategoryPlatform,
	"shein":          CategoryPlatform,
	"binance":        CategoryPlatform,
	"coinbase":       CategoryPlatform,
	"revolut":        CategoryPlatform,
	"wise":           CategoryPlatform,
	"uber":           CategoryPlatform,
	"expedia":        CategoryPlatform,
	"tripadvisor":    CategoryPlatform,
	"nordvpn":        CategoryOther,
	"expressvpn":     CategoryOther,
	"mullvad":        CategoryOther,
	"mozilla":        CategoryOther,
	"brave":          CategoryOther,
	"aparat":         CategoryMedia,
	"digikala":       CategoryPlatform,
	"snapp":          CategoryPlatform,
	"tapsi":          CategoryPlatform,
	"divar":          CategoryPlatform,

	"telemetry-common": CategoryOther,
}

// Category returns the display category for a curated group key, or
// CategoryOther when the key has no entry (a new group added without
// touching this table still renders, just in the catch-all section).
func Category(key string) string {
	if c, ok := categories[key]; ok {
		return c
	}
	return CategoryOther
}

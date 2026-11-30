package groups

// Third batch of group badges (see icons_more.go for the helpers).

func svgLine() string {
	return badge("#06c755", `<path d="M32 14c-12 0-21 7.5-21 16.5 0 8 7 14.7 16.6 16l-1 6c0 1 1 1.6 2 1 7-4.5 17-11 21-16.5 2.300-3 3.400-6 3.400-6.500C53 21.500 44 14 32 14z" fill="#ffffff"/>`+txt("36", "11", "#06c755", "LINE"))
}

func svgKakao() string {
	return badge("#fee500", `<ellipse cx="32" cy="30" rx="20" ry="15" fill="#3c1e1e"/><path d="M20 40l-3 9 10-6z" fill="#3c1e1e"/>`+txt("35", "11", "#fee500", "TALK"))
}

func svgBluesky() string {
	return badge("#1185fe", `<path d="M18 16c6 4 11 12 14 17 3-5 8-13 14-17 4-3 10-5 10 2 0 1.500-1 12-1.500 14-2 6-8 7.500-14 6.500 10 2 12 7.500 7 13-10 10-14-2.500-15.500-6l-.5-1.500-.5 1.500C30 49 26 61.500 16 51.500c-5-5.500-3-11 7-13-6 1-12-.5-14-6.500C8.500 30 8 19.500 8 18c0-7 6-5 10-2z" fill="#ffffff" transform="translate(4.500 2) scale(.86)"/>`)
}

func svgTumblr() string {
	return badge("#001935", txt("45", "34", "#ffffff", "t"))
}

func svgQuora() string {
	return badge("#b92b27", txt("45", "32", "#ffffff", "Q"))
}

func svgVk() string {
	return badge("#0077ff", txt("41", "24", "#ffffff", "VK"))
}

func svgMatrix() string {
	return badge("#0dbd8b", `<g fill="none" stroke="#ffffff" stroke-width="4.500" stroke-linecap="round"><path d="M26 14a14 14 0 0 1 14 14"/><path d="M50 26a14 14 0 0 1-14 14"/><path d="M38 50a14 14 0 0 1-14-14"/><path d="M14 38a14 14 0 0 1 14-14"/></g>`)
}

func svgSubstack() string {
	return badge("#ff6719", `<g fill="#ffffff"><rect x="16" y="15" width="32" height="5"/><rect x="16" y="24" width="32" height="5"/><path d="M16 33h32v17l-16-8-16 8z"/></g>`)
}

func svgPatreon() string {
	return badge("#141518", `<circle cx="37" cy="27" r="13" fill="#ff424d"/><rect x="14" y="14" width="7" height="36" fill="#ffffff"/>`)
}

func svgAudible() string {
	return badge("#f8991c", `<g fill="none" stroke="#ffffff" stroke-width="4" stroke-linecap="round"><path d="M12 34c10-8 30-8 40 0"/><path d="M19 40c7-5 19-5 26 0"/><path d="M26 46c3.500-2 8.500-2 12 0"/></g>`)
}

func svgBandcamp() string {
	return badge("#1da0c3", `<path d="M24 22h28L40 42H12z" fill="#ffffff"/>`)
}

func svgPlex() string {
	return badge("#2d2d30", `<path d="M22 14h12l12 18-12 18H22l12-18z" fill="#e5a00d"/>`)
}

func svgParamountPlus() string {
	return badge("#0064ff", `<path d="M12 46l14-22 6 8 5-6 15 20z" fill="#ffffff"/>`+txt("22", "11", "#ffffff", "★ ★ ★"))
}

func svgPeacock() string {
	return badge("#000000", `<g><circle cx="17" cy="38" r="4" fill="#ffd200"/><circle cx="24" cy="38" r="4" fill="#ff8a00"/><circle cx="31" cy="38" r="4" fill="#ef1541"/><circle cx="38" cy="38" r="4" fill="#6e55dc"/><circle cx="45" cy="38" r="4" fill="#069de0"/><circle cx="52" cy="38" r="4" fill="#05ac3f"/></g>`+txt("30", "13", "#ffffff", "peacock"))
}

func svgDailymotion() string {
	return badge("#0d0d0d", txt("45", "34", "#ffffff", "d"))
}

func svgImdb() string {
	return badge("#f5c518", txt("39", "19", "#000000", "IMDb"))
}

func svgKick() string {
	return badge("#0b0e0f", `<path d="M16 14h10v10h4v-5h5v-5h10v10h-5v5h-5v6h5v5h5v10H35v-5h-5v-5h-4v10H16z" fill="#53fc18"/>`)
}

func svgBox() string {
	return badge("#0061d5", txt("40", "22", "#ffffff", "box"))
}

func svgEvernote() string {
	return badge("#00a82d", `<path d="M24 14h16a8 8 0 0 1 8 8v18c0 6-4 10-10 10h-6c-4 0-6-3-4-6h6c3 0 4-2 4-4H26c-5 0-10-5-10-12v-6l8-8z" fill="#ffffff"/><path d="M16 22h8v-8z" fill="#c9f0d3"/>`)
}

func svgTodoist() string {
	return badge("#e44332", `<g fill="none" stroke="#ffffff" stroke-width="4.500" stroke-linecap="round" stroke-linejoin="round"><path d="M14 22l6 4 14-8"/><path d="M14 33l6 4 14-8"/><path d="M14 44l6 4 14-8"/></g>`)
}

func svgAsana() string {
	return badge("#ffffff", `<circle cx="32" cy="22" r="8" fill="#f06a6a"/><circle cx="20" cy="40" r="8" fill="#f06a6a"/><circle cx="44" cy="40" r="8" fill="#f06a6a"/>`)
}

func svgMonday() string {
	return badge("#1f1f2e", `<g stroke-width="8" stroke-linecap="round"><path d="M14 44l8-20" stroke="#ff3d57"/><path d="M28 44l8-20" stroke="#ffcb00"/></g><circle cx="48" cy="42" r="5" fill="#00d647"/>`)
}

func svgClickup() string {
	return badge("#ffffff", `<path d="M14 40l7-6c3 4 6.500 6 11 6s8-2 11-6l7 6c-4.500 6-10.500 9-18 9s-13.500-3-18-9z" fill="#7b68ee"/><path d="M32 15l-15 13 6 6 9-8 9 8 6-6z" fill="#ff02f0"/>`)
}

func svgAirtable() string {
	return badge("#ffffff", `<path d="M30 13L12 20l18 7 20-7z" fill="#fcb400"/><path d="M34 31v19l17-7V24z" fill="#18bfff"/><path d="M30 32L12 25v18l18 8z" fill="#f82b60"/>`)
}

func svgMiro() string {
	return badge("#ffd02f", `<g fill="#050038"><path d="M40 14h7l-6 18 10-18h7L48 50h-7l6-20-10 20h-6l2-20-8 20h-7l12-36h7l-3 18z" transform="translate(-6 0)"/></g>`)
}

func svgLinear() string {
	return badge("#5e6ad2", `<circle cx="32" cy="32" r="18" fill="#ffffff"/><g stroke="#5e6ad2" stroke-width="3"><path d="M14 33l17 17M14.500 27l22.500 22.500M17 20l27 27M22 15l27 27"/></g>`)
}

func svgObsidian() string {
	return badge("#2a2340", `<path d="M26 12l14 6 8 20-10 14-16-4-6-14z" fill="#a88bfa"/><path d="M26 12l4 22-14 0z" fill="#7c5ce0"/><path d="M30 34l8 18-16-4z" fill="#c4b2ff"/>`)
}

func svgOnepassword() string {
	return badge("#0a2d78", `<circle cx="32" cy="32" r="19" fill="#ffffff"/><rect x="28" y="20" width="8" height="24" rx="3" fill="#0a2d78"/>`)
}

func svgBitwarden() string {
	return badge("#175ddc", `<path d="M16 13h32v20c0 10-8 16-16 20-8-4-16-10-16-20z" fill="#ffffff"/><path d="M32 18h11v15c0 7-5 11-11 14z" fill="#175ddc"/>`)
}

func svgGrammarly() string {
	return badge("#15c39a", txt("44", "32", "#ffffff", "G"))
}

func svgDeepl() string {
	return badge("#0f2b46", `<path d="M32 12l17 10v20L32 52 15 42V22z" fill="#ffffff"/><g fill="#0f2b46"><circle cx="27" cy="26" r="3"/><circle cx="37" cy="32" r="3"/><circle cx="27" cy="38" r="3"/></g><path d="M27 26l10 6-10 6" fill="none" stroke="#0f2b46" stroke-width="2"/>`)
}

func svgWebex() string {
	return badge("#0b1b2c", `<g fill="none" stroke-width="6" stroke-linecap="round"><path d="M14 28c3 14 9 14 12 0s9-14 12 0" stroke="#07c1e4"/><path d="M26 36c3 14 9 14 12 0s9-14 12 0" stroke="#78d64b"/></g>`)
}

func svgTeamviewer() string {
	return badge("#0e8ee9", `<circle cx="32" cy="32" r="19" fill="#ffffff"/><path d="M15 32l9-7v4h16v-4l9 7-9 7v-4H24v4z" fill="#0e8ee9"/>`)
}

func svgAnydesk() string {
	return badge("#ffffff", `<path transform="rotate(45 24 32)" d="M16 24h16v16H16z" fill="#ef443b"/><path transform="rotate(45 40 32)" d="M32 24h16v16H32z" fill="#ef443b" opacity="0.6"/>`)
}

func svgGitlab() string {
	return badge("#ffffff", `<path d="M32 51L12 36l4-22 6 15h20l6-15 4 22z" fill="#fc6d26"/><path d="M32 51l-10-22h20z" fill="#e24329"/><path d="M12 36l4-7h6l10 22z" fill="#fca326"/>`)
}

func svgPostman() string {
	return badge("#ff6c37", `<circle cx="32" cy="32" r="18" fill="#ffffff"/><path d="M24 40l8-8 4 4zM32 32l10-10 3 3-10 10z" fill="#ff6c37"/>`)
}

func svgDigitalocean() string {
	return badge("#0080ff", `<path d="M32 50V42a10 10 0 1 0-10-10h-8a18 18 0 1 1 18 18z" fill="#ffffff"/><rect x="24" y="36" width="8" height="6" fill="#ffffff"/><rect x="18" y="42" width="6" height="6" fill="#ffffff"/>`)
}

func svgReplit() string {
	return badge("#0e1525", `<g fill="#f26207"><path d="M18 14h13a2 2 0 0 1 2 2v10H18z"/><path d="M33 26h13a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H33z"/><path d="M18 38h15v10a2 2 0 0 1-2 2H18z"/></g>`)
}

func svgDuckduckgo() string {
	return badge("#de5833", `<circle cx="32" cy="32" r="19" fill="#ffffff"/><circle cx="32" cy="32" r="15" fill="#de5833"/><circle cx="28" cy="27" r="3" fill="#ffffff"/><circle cx="29" cy="27" r="1.500" fill="#2d4f8e"/><path d="M30 34h10l-4 4h-6z" fill="#fdd209"/><path d="M28 40c2 6 0 10 0 10" stroke="#ffffff" stroke-width="4" fill="none"/>`)
}

func svgDeepseek() string {
	return badge("#4d6bfe", `<path d="M12 34c4 10 16 16 26 12 6-2 10-8 12-14l4-2-3-2c1-4 0-6-2-6s-3 3-3 6c-6 2-10 0-12-4s-8-6-12-4c-6 3-10 8-10 14z" fill="#ffffff"/><circle cx="40" cy="30" r="2" fill="#4d6bfe"/>`)
}

func svgMidjourney() string {
	return badge("#000000", `<path d="M30 12c8 10 12 22 10 30H16c6-6 12-18 14-30z" fill="#ffffff"/><path d="M33 20c6 6 12 14 14 22h-5c0-8-4-16-9-22z" fill="#ffffff" opacity="0.7"/><path d="M12 46h40l-4 6H18z" fill="#ffffff"/>`)
}

func svgCharacterAi() string {
	return badge("#18181b", txt("40", "20", "#ffffff", "c.ai"))
}

func svgPoe() string {
	return badge("#5d5cde", `<rect x="13" y="18" width="38" height="24" rx="8" fill="#ffffff"/><path d="M22 42l-3 9 10-9z" fill="#ffffff"/><circle cx="25" cy="30" r="3" fill="#5d5cde"/><circle cx="39" cy="30" r="3" fill="#5d5cde"/>`)
}

func svgElevenlabs() string {
	return badge("#000000", `<rect x="22" y="14" width="7" height="36" rx="1" fill="#ffffff"/><rect x="35" y="14" width="7" height="36" rx="1" fill="#ffffff"/>`)
}

func svgSuno() string {
	return badge("#111111", `<path d="M44 20c-4-4-14-4-16 2-2 8 18 6 16 16-2 7-14 7-18 2" fill="none" stroke="#ffffff" stroke-width="5" stroke-linecap="round"/>`)
}

func svgOpenrouter() string {
	return badge("#0f1117", `<g fill="none" stroke="#ffffff" stroke-width="4" stroke-linecap="round"><path d="M12 32h10c6 0 8-12 16-12h10"/><path d="M22 32c6 0 8 12 16 12h10"/></g><path d="M48 15l6 5-6 5zM48 39l6 5-6 5z" fill="#ffffff"/>`)
}

func svgGroq() string {
	return badge("#f55036", `<circle cx="32" cy="28" r="12" fill="none" stroke="#ffffff" stroke-width="5"/><path d="M44 28v6c0 10-6 16-16 16" fill="none" stroke="#ffffff" stroke-width="5"/>`)
}

func svgEa() string {
	return badge("#ff4747", `<circle cx="32" cy="32" r="19" fill="none" stroke="#ffffff" stroke-width="3"/>`+txt("39", "19", "#ffffff", "EA"))
}

func svgUbisoft() string {
	return badge("#000000", `<path d="M32 12a20 20 0 1 0 20 20h-6a14 14 0 1 1-14-14z" fill="#ffffff"/><circle cx="34" cy="30" r="6" fill="none" stroke="#ffffff" stroke-width="3"/>`)
}

func svgNintendo() string {
	return badge("#e60012", `<rect x="8" y="22" width="48" height="20" rx="10" fill="none" stroke="#ffffff" stroke-width="3"/>`+txt("36", "10", "#ffffff", "Nintendo"))
}

func svgGog() string {
	return badge("#86328a", txt("40", "20", "#ffffff", "GOG"))
}

func svgChess() string {
	return badge("#302e2b", `<path d="M26 18a6 6 0 1 1 12 0c0 3-2 5-3 6l3 14h-12l3-14c-1-1-3-3-3-6z" fill="#81b64c"/><rect x="20" y="40" width="24" height="8" rx="2" fill="#81b64c"/>`)
}

func svgEtsy() string {
	return badge("#f1641e", txt("44", "32", "#ffffff", "E"))
}

func svgWalmart() string {
	return badge("#0071ce", `<g fill="#ffc220"><rect transform="rotate(0 32 32)" x="29.500" y="12" width="5" height="12" rx="2.500"/><rect transform="rotate(60 32 32)" x="29.500" y="12" width="5" height="12" rx="2.500"/><rect transform="rotate(120 32 32)" x="29.500" y="12" width="5" height="12" rx="2.500"/><rect transform="rotate(180 32 32)" x="29.500" y="12" width="5" height="12" rx="2.500"/><rect transform="rotate(240 32 32)" x="29.500" y="12" width="5" height="12" rx="2.500"/><rect transform="rotate(300 32 32)" x="29.500" y="12" width="5" height="12" rx="2.500"/></g>`)
}

func svgTemu() string {
	return badge("#fb7701", txt("40", "19", "#ffffff", "TEMU"))
}

func svgShein() string {
	return badge("#000000", txt("44", "32", "#ffffff", "S"))
}

func svgBinance() string {
	return badge("#2b2f36", `<g fill="#f0b90b"><path transform="rotate(45 32 32)" d="M28 28h8v8h-8z"/><path transform="rotate(45 32 18)" d="M29 15h6v6h-6z"/><path transform="rotate(45 32 46)" d="M29 43h6v6h-6z"/><path transform="rotate(45 18 32)" d="M15 29h6v6h-6z"/><path transform="rotate(45 46 32)" d="M43 29h6v6h-6z"/></g>`)
}

func svgCoinbase() string {
	return badge("#0052ff", `<circle cx="32" cy="32" r="18" fill="#ffffff"/><rect x="26" y="26" width="12" height="12" rx="2" fill="#0052ff"/>`)
}

func svgRevolut() string {
	return badge("#191c1f", txt("44", "32", "#ffffff", "R"))
}

func svgWise() string {
	return badge("#9fe870", `<path d="M18 22h28l-14 24h-8l8-14H14z" fill="#163300"/>`)
}

func svgUber() string {
	return badge("#000000", txt("39", "18", "#ffffff", "Uber"))
}

func svgExpedia() string {
	return badge("#191e3b", `<circle cx="32" cy="32" r="18" fill="#fddb32"/><path d="M22 40l14-14h-8v-4h14v14h-4v-8L24 42z" fill="#191e3b"/>`)
}

func svgTripadvisor() string {
	return badge("#34e0a1", `<circle cx="22" cy="34" r="9" fill="#ffffff" stroke="#000000" stroke-width="3"/><circle cx="42" cy="34" r="9" fill="#ffffff" stroke="#000000" stroke-width="3"/><circle cx="22" cy="34" r="3.500" fill="#000000"/><circle cx="42" cy="34" r="3.500" fill="#000000"/><path d="M14 24c10-6 26-6 36 0" fill="none" stroke="#000000" stroke-width="3"/>`)
}

func svgNordvpn() string {
	return badge("#4687ff", `<path d="M12 46l13-26 6 11 4-6 17 21h-6l-11-13-4 6-6-10-7 17z" fill="#ffffff"/>`)
}

func svgExpressvpn() string {
	return badge("#da3940", txt("41", "22", "#ffffff", "EV"))
}

func svgMullvad() string {
	return badge("#192e45", `<circle cx="32" cy="34" r="16" fill="#d0933a"/><circle cx="26" cy="30" r="2.500" fill="#192e45"/><circle cx="38" cy="30" r="2.500" fill="#192e45"/><path d="M28 38h8l-4 4z" fill="#192e45"/><path d="M20 20l6 4M44 20l-6 4" stroke="#ffd524" stroke-width="3" stroke-linecap="round"/>`)
}

func svgMozilla() string {
	return badge("#20123a", `<circle cx="32" cy="33" r="18" fill="#ff7139"/><path d="M32 15a18 18 0 0 1 14 7c-6-2-10 2-10 6 0 5 6 6 8 4-1 8-8 12-14 12a14 14 0 0 1-12-21c0 6 4 8 6 8-2-6 2-14 8-16z" fill="#ffbd4f"/>`)
}

func svgBrave() string {
	return badge("#fb542b", `<path d="M20 14h24l6 8-3 14-15 14-15-14-3-14z" fill="#ffffff"/><path d="M26 28l6 4 6-4-2 10-4 3-4-3z" fill="#fb542b"/>`)
}

func svgAparat() string {
	return badge("#ed145b", `<circle cx="32" cy="32" r="18" fill="#ffffff"/><circle cx="32" cy="32" r="4" fill="#ed145b"/><circle cx="32" cy="22" r="4.500" fill="#ed145b"/><circle cx="42" cy="32" r="4.500" fill="#ed145b"/><circle cx="32" cy="42" r="4.500" fill="#ed145b"/><circle cx="22" cy="32" r="4.500" fill="#ed145b"/>`)
}

func svgDigikala() string {
	return badge("#ef394e", txt("44", "30", "#ffffff", "dk"))
}

func svgSnapp() string {
	return badge("#00d170", txt("44", "32", "#ffffff", "S"))
}

func svgDivar() string {
	return badge("#a62626", txt("40", "19", "#ffffff", "divar"))
}

// svgCloudflare: white badge with the orange cloud.
func svgCloudflare() string {
	return whiteBadge(`<path d="M44 42H14a7 7 0 0 1 1-14 10 10 0 0 1 19-4 8 8 0 0 1 11 7 6 6 0 0 1 4 11z" fill="#f38020"/>` +
		`<path d="M44 42h7a6 6 0 0 0-5-8c-1 0-2 0-2 1z" fill="#faad3f"/>`)
}

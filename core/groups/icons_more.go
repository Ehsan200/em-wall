package groups

// More brand glyphs, in the same 64×64 rounded-square badge as svgBranded.
// Simplified marks — recognisable at the 16–24px the UI draws them, not
// pixel copies of the trademarks. Any of them can still be overridden by a
// real icons/<key>.svg|.png|.ico (see LoadIcon).

const badgeOpen = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" preserveAspectRatio="xMidYMid meet">`

func badge(fill, body string) string {
	return badgeOpen + `<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="` + fill + `"/>` + body + `</svg>`
}

// svgKubernetes: blue badge with the white seven-spoke helm.
func svgKubernetes() string {
	spokes := ""
	for _, a := range []string{"0", "51.43", "102.86", "154.29", "205.71", "257.14", "308.57"} {
		spokes += `<path transform="rotate(` + a + ` 32 32)" d="M32 32V15"/>`
	}
	return badge("#326ce5", `<g fill="none" stroke="#ffffff" stroke-linecap="round">`+
		`<circle cx="32" cy="32" r="14" stroke-width="3.5"/><g stroke-width="3">`+spokes+`</g></g>`+
		`<circle cx="32" cy="32" r="4" fill="#ffffff"/>`)
}

// svgMedium: black badge with the three ellipses.
func svgMedium() string {
	return badge("#000000", `<ellipse cx="22" cy="32" rx="10" ry="11" fill="#ffffff"/>`+
		`<ellipse cx="40" cy="32" rx="5" ry="10.5" fill="#ffffff"/><ellipse cx="50" cy="32" rx="2" ry="9.5" fill="#ffffff"/>`)
}

// svgRuby: red badge with a white faceted gem.
func svgRuby() string {
	return badge("#cc342d", `<path d="M20 18h24l8 10-20 22-20-22z" fill="#ffffff"/>`+
		`<path d="M12 28h40M20 18l6 10 6-10 6 10 6-10M26 28l6 22 6-22" fill="none" stroke="#cc342d" stroke-width="2"/>`)
}

// svgTerraform: purple badge with the four parallelogram blocks.
func svgTerraform() string {
	return badge("#7b42bc", `<g fill="#ffffff"><path d="M12 9l11 6.3v12.7L12 21.7z"/>`+
		`<path d="M26 17l11 6.3V36l-11-6.3z"/><path d="M40 23.3L51 17v12.7L40 36z" opacity="0.7"/>`+
		`<path d="M26 38l11 6.3V57l-11-6.3z"/></g>`)
}

// svgPHP: indigo badge with the white oval and "php".
func svgPHP() string {
	return badge("#777bb4", `<ellipse cx="32" cy="32" rx="25" ry="14" fill="#ffffff"/>`+
		`<text x="32" y="38.5" font-family="Helvetica,Arial,sans-serif" font-size="17" font-weight="700" font-style="italic" text-anchor="middle" fill="#4f5b93">php</text>`)
}

// svgGoogleMeet: white badge with a green camera.
func svgGoogleMeet() string {
	return badgeOpen + `<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#ffffff" stroke="#dadce0" stroke-width="1.5"/>` +
		`<rect x="12" y="21" width="28" height="22" rx="4" fill="#00832d"/><path d="M40 29l12-8v22l-12-8z" fill="#00ac47"/>` +
		`<path d="M12 25a4 4 0 0 1 4-4h8v8H12z" fill="#ea4335"/></svg>`
}

// ---- badges for the groups added with these icons ----

// svgNetflix: black badge with the red ribbon "N".
func svgNetflix() string {
	return badge("#000000", `<path d="M20 12h8v40l-8-1z" fill="#b1060f"/><path d="M36 12h8v39l-8 1z" fill="#b1060f"/>`+
		`<path d="M20 12h8l16 40h-8z" fill="#e50914"/>`)
}

// svgTwitch: purple badge with the white chat glyph and two bars.
func svgTwitch() string {
	return badge("#9146ff", `<path d="M17 13h32v22l-9 9h-7l-6 6v-6h-10z" fill="#ffffff"/>`+
		`<path d="M28 22v10M38 22v10" stroke="#9146ff" stroke-width="4"/>`)
}

// svgDiscord: blurple badge with the white controller face.
func svgDiscord() string {
	return badge("#5865f2", `<path d="M19 20c4-2 8-3 10-3l1 2.5c1.3-.2 2.7-.2 4 0L35 17c2 0 6 1 10 3 4 6 6 13 5.5 21-4 3-8 4.5-10 5l-2.5-3.5c1.5-.5 3-1.3 4-2-6 2.8-14 2.8-20 0 1 .7 2.5 1.5 4 2L23.5 46c-2-.5-6-2-10-5-.5-8 1.5-15 5.5-21z" fill="#ffffff"/>`+
		`<ellipse cx="26" cy="33" rx="3.5" ry="4" fill="#5865f2"/><ellipse cx="38" cy="33" rx="3.5" ry="4" fill="#5865f2"/>`)
}

// svgSlack: white badge with the four coloured rounded bars.
func svgSlack() string {
	return badgeOpen + `<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#ffffff" stroke="#e0e0e0" stroke-width="1.5"/>` +
		`<g stroke-width="7" stroke-linecap="round">` +
		`<path d="M26 14v18" stroke="#36c5f0"/><path d="M32 26h18" stroke="#2eb67d"/>` +
		`<path d="M38 50V32" stroke="#ecb22e"/><path d="M32 38H14" stroke="#e01e5a"/></g>` +
		`<g stroke-width="7" stroke-linecap="round"><path d="M14 26h.1" stroke="#36c5f0"/><path d="M38 14h.1" stroke="#2eb67d"/>` +
		`<path d="M50 38h.1" stroke="#ecb22e"/><path d="M26 50h.1" stroke="#e01e5a"/></g></svg>`
}

// svgZoom: blue badge with the white video camera.
func svgZoom() string {
	return badge("#2d8cff", `<rect x="12" y="22" width="28" height="20" rx="5" fill="#ffffff"/>`+
		`<path d="M42 29l10-6v18l-10-6z" fill="#ffffff"/>`)
}

// svgReddit: orange badge with the white alien head.
func svgReddit() string {
	return badge("#ff4500", `<ellipse cx="32" cy="38" rx="17" ry="12" fill="#ffffff"/>`+
		`<circle cx="15.5" cy="31" r="4" fill="#ffffff"/><circle cx="48.5" cy="31" r="4" fill="#ffffff"/>`+
		`<path d="M32 26l3-12 9 2" fill="none" stroke="#ffffff" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"/>`+
		`<circle cx="45" cy="16" r="3.5" fill="#ffffff"/>`+
		`<circle cx="25.5" cy="36" r="3" fill="#ff4500"/><circle cx="38.5" cy="36" r="3" fill="#ff4500"/>`+
		`<path d="M25 43c4 3 10 3 14 0" fill="none" stroke="#ff4500" stroke-width="2" stroke-linecap="round"/>`)
}

// svgTikTok: black badge with the note in cyan/red offsets.
func svgTikTok() string {
	note := func(dx, dy, c string) string {
		return `<path transform="translate(` + dx + ` ` + dy + `)" d="M34 12h7c0 5 4 9 9 9v7c-3.5 0-6.5-1-9-2.7V40a11 11 0 1 1-11-11v7a4 4 0 1 0 4 4z" fill="` + c + `"/>`
	}
	return badge("#000000", note("-1.5", "-1.5", "#25f4ee")+note("1.5", "1.5", "#fe2c55")+note("0", "0", "#ffffff"))
}

// svgDropbox: blue badge with the white open box of diamonds.
func svgDropbox() string {
	d := func(x, y string) string {
		return `<path transform="translate(` + x + ` ` + y + `)" d="M0 5l10-6.5 10 6.5-10 6.5z" fill="#ffffff"/>`
	}
	return badge("#0061ff", d("12", "18")+d("32", "18")+d("12", "31")+d("32", "31")+
		`<path d="M22 44.5l10-6.5 10 6.5-10 6.5z" fill="#ffffff"/>`)
}

// svgSteam: dark navy badge with the white piston-and-wheel mark.
func svgSteam() string {
	return badge("#171a21", `<circle cx="40" cy="25" r="10" fill="none" stroke="#ffffff" stroke-width="3.5"/>`+
		`<circle cx="40" cy="25" r="4.5" fill="#ffffff"/>`+
		`<path d="M33 31L22 39" stroke="#ffffff" stroke-width="5" stroke-linecap="round"/>`+
		`<circle cx="21" cy="41" r="6" fill="#171a21" stroke="#ffffff" stroke-width="3.5"/>`)
}

// svgAmazon: dark badge with a white "a" and the orange smile arrow.
func svgAmazon() string {
	return badge("#232f3e", `<text x="32" y="38" font-family="Helvetica,Arial,sans-serif" font-size="30" font-weight="700" text-anchor="middle" fill="#ffffff">a</text>`+
		`<path d="M15 43c10 6 24 6 33 0" fill="none" stroke="#ff9900" stroke-width="3.5" stroke-linecap="round"/>`+
		`<path d="M43 40l6 2.5-2.5 5.5" fill="none" stroke="#ff9900" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"/>`)
}

// txt is a centred bold label for wordmark-style logos.
func txt(y, size, fill, s string) string {
	return `<text x="32" y="` + y + `" font-family="-apple-system,Helvetica Neue,Helvetica,Arial,sans-serif" font-size="` + size +
		`" font-weight="800" letter-spacing="-0.5" text-anchor="middle" fill="` + fill + `">` + s + `</text>`
}

// ---- redrawn letter badges ----

// svgCopilot: dark badge with Copilot's goggles face.
func svgCopilot() string {
	return badge("#0d1117", `<path d="M12 34c0-10 4-17 20-17s20 7 20 17v6c0 4-9 9-20 9s-20-5-20-9z" fill="#ffffff"/>`+
		`<rect x="17" y="25" width="12" height="10" rx="4" fill="#0d1117"/><rect x="35" y="25" width="12" height="10" rx="4" fill="#0d1117"/>`+
		`<path d="M27 41v3M37 41v3" stroke="#8957e5" stroke-width="3" stroke-linecap="round"/>`)
}

// svgKimi: black badge, white "K" with Kimi's blue dot.
func svgKimi() string {
	return badge("#000000", `<path d="M19 16v32M19 34l16-18M24 29l13 19" fill="none" stroke="#ffffff" stroke-width="6" stroke-linecap="round" stroke-linejoin="round"/>`+
		`<circle cx="46" cy="19" r="5" fill="#1783ff"/>`)
}

// svgMaven: white badge with the red-to-orange feather.
func svgMaven() string {
	return badgeOpen + `<defs><linearGradient id="f" x1="0" y1="1" x2="1" y2="0"><stop offset="0" stop-color="#c71a36"/><stop offset="0.6" stop-color="#e8702a"/><stop offset="1" stop-color="#f6d143"/></linearGradient></defs>` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#ffffff" stroke="#e0e0e0" stroke-width="1.5"/>` +
		`<path d="M16 50C20 33 32 17 50 12c-2 17-14 31-30 36z" fill="url(#f)"/>` +
		`<path d="M16 50l28-32" stroke="#ffffff" stroke-width="2" stroke-linecap="round"/></svg>`
}

// svgDotNet: purple badge with the ".NET" wordmark.
func svgDotNet() string {
	return badge("#512bd4", txt("39", "19", "#ffffff", ".NET"))
}

// svgBooking: navy badge with the white "B" and the light-blue dot.
func svgBooking() string {
	return badge("#003580", txt("44", "34", "#ffffff", "B")+`<circle cx="46" cy="41" r="4.5" fill="#00a2ff"/>`)
}

// svgWebRTC: dark badge with four overlapping coloured discs around a
// white camera.
func svgWebRTC() string {
	return badge("#1f2937", `<circle cx="24" cy="24" r="12" fill="#f4b400"/><circle cx="40" cy="24" r="12" fill="#db4437" opacity="0.9"/>`+
		`<circle cx="24" cy="40" r="12" fill="#4285f4" opacity="0.9"/><circle cx="40" cy="40" r="12" fill="#0f9d58" opacity="0.9"/>`+
		`<rect x="20" y="26" width="17" height="12" rx="3" fill="#ffffff"/><path d="M38 30l6-4v12l-6-4z" fill="#ffffff"/>`)
}

// svgTelemetry: purple badge with a white pulse line over bars.
func svgTelemetry() string {
	return badge("#6c5ce7", `<g fill="#a29bfe"><rect x="14" y="38" width="7" height="12" rx="2"/><rect x="25" y="30" width="7" height="20" rx="2"/>`+
		`<rect x="36" y="34" width="7" height="16" rx="2"/><rect x="47" y="24" width="5" height="26" rx="2"/></g>`+
		`<path d="M10 28h10l5-11 7 20 5-12h17" fill="none" stroke="#ffffff" stroke-width="3.5" stroke-linecap="round" stroke-linejoin="round"/>`)
}

// ---- badges for the second batch of groups ----

func svgSnapchat() string {
	return badge("#fffc00", `<path d="M32 13c-8 0-12 6-12 12v6l-4-1c-1 0-2 2 0 3l4 2c-1 4-4 7-8 8 0 2 4 2 6 3l1 3c2 0 4-1 7 0 2 1 4 3 6 3s4-2 6-3c3-1 5 0 7 0l1-3c2-1 6-1 6-3-4-1-7-4-8-8l4-2c2-1 1-3 0-3l-4 1v-6c0-6-4-12-12-12z" fill="#ffffff" stroke="#000000" stroke-width="2.5" stroke-linejoin="round"/>`)
}

func svgPinterest() string {
	return badge("#e60023", `<circle cx="32" cy="32" r="20" fill="#ffffff"/>`+
		`<path d="M30 52l4-16M28 36c-3-7 0-14 7-14 6 0 9 4 8 9-1 6-5 9-9 8-3-1-3-4-2-7" fill="none" stroke="#e60023" stroke-width="4.5" stroke-linecap="round" stroke-linejoin="round"/>`)
}

// svgWallhaven: a framed landscape (sun over two peaks), the generic
// "wallpaper" picture, on Wallhaven's slate blue.
func svgWallhaven() string {
	return badge("#3d5a80", `<rect x="13" y="17" width="38" height="30" rx="4" fill="none" stroke="#ffffff" stroke-width="4"/>`+
		`<circle cx="40" cy="27" r="4" fill="#ffffff"/>`+
		`<path d="M16 44l11-13 8 9 5-5 9 9z" fill="#ffffff"/>`)
}

func svgSignal() string {
	return badge("#3a76f0", `<path d="M32 13a19 19 0 0 0-16.4 28.6L13 51l9.4-2.6A19 19 0 1 0 32 13z" fill="#ffffff"/>`+
		`<circle cx="32" cy="32" r="12" fill="none" stroke="#3a76f0" stroke-width="2.5" stroke-dasharray="4 3"/>`)
}

func svgViber() string {
	return badge("#7360f2", `<path d="M32 12c-11 0-19 6-19 17 0 7 3 11 7 14v8l7-5h5c11 0 19-6 19-17s-8-17-19-17z" fill="#ffffff"/>`+
		`<path d="M25 22c-2 0-3 2-2 4 2 6 6 10 12 13 2 1 4 0 4-2l-1-3-4-1-2 2c-3-1-5-4-6-6l2-2-1-4z" fill="#7360f2"/>`)
}

func svgWeChat() string {
	return badge("#07c160", `<ellipse cx="26" cy="27" rx="15" ry="12" fill="#ffffff"/><path d="M17 36l-3 6 8-3z" fill="#ffffff"/>`+
		`<ellipse cx="40" cy="38" rx="13" ry="10.5" fill="#ffffff" stroke="#07c160" stroke-width="2.5"/><path d="M47 46l3 5-7-3z" fill="#ffffff"/>`+
		`<circle cx="21" cy="25" r="2" fill="#07c160"/><circle cx="31" cy="25" r="2" fill="#07c160"/>`+
		`<circle cx="36" cy="37" r="1.7" fill="#07c160"/><circle cx="44" cy="37" r="1.7" fill="#07c160"/>`)
}

func svgDeezer() string {
	bar := func(x, y, h, c string) string {
		return `<rect x="` + x + `" y="` + y + `" width="7" height="` + h + `" rx="1.5" fill="` + c + `"/>`
	}
	return badge("#121216", bar("12", "38", "12", "#ff0092")+bar("21", "30", "20", "#ffc000")+
		bar("30", "22", "28", "#00c7f2")+bar("39", "30", "20", "#a238ff")+bar("48", "16", "34", "#ef5466"))
}

func svgTidal() string {
	d := func(x, y string) string {
		return `<path transform="translate(` + x + ` ` + y + `)" d="M0 0l8 8-8 8-8-8z" fill="#ffffff"/>`
	}
	return badge("#000000", d("16", "18")+d("32", "18")+d("48", "18")+d("32", "34"))
}

func svgDisneyPlus() string {
	return badgeOpen + `<defs><linearGradient id="d" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#0e1a5a"/><stop offset="1" stop-color="#05365f"/></linearGradient></defs>` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="url(#d)"/>` +
		`<path d="M10 34C18 16 46 14 56 30" fill="none" stroke="#8ad4ff" stroke-width="2.5" stroke-linecap="round"/>` +
		txt("47", "24", "#ffffff", "D+") + `</svg>`
}

func svgMax() string {
	return badge("#002be7", txt("40", "22", "#ffffff", "max"))
}

func svgHulu() string {
	return badge("#0b0c0f", txt("40", "21", "#1ce783", "hulu"))
}

func svgVimeo() string {
	return badge("#1ab7ea", `<path d="M14 24l3 3c3-3 5-3 6 2l4 15c1 4 3 5 6 3 6-5 13-15 15-23 1-6-3-8-8-6 2 1 3 4 1 7-5 9-7 10-8 4l-3-13c-1-6-4-7-9-3z" fill="#ffffff"/>`)
}

func svgEpicGames() string {
	return badge("#2a2a2a", `<path d="M15 10h34v36L32 54 15 46z" fill="#ffffff"/>`+txt("38", "16", "#2a2a2a", "EPIC"))
}

func svgRiotGames() string {
	return badge("#eb0029", `<path d="M14 18l30-6 6 30-8 2-3-6-4 7-7 1-2-6-3 7-6 1z" fill="#ffffff"/>`+
		`<path d="M16 50h32" stroke="#ffffff" stroke-width="4" stroke-linecap="round"/>`)
}

func svgRoblox() string {
	return badge("#111111", `<path transform="rotate(15 32 32)" d="M14 14h36v36H14z" fill="#ffffff"/>`+
		`<path transform="rotate(15 32 32)" d="M28 28h8v8h-8z" fill="#111111"/>`)
}

func svgWikipedia() string {
	return badgeOpen + `<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#ffffff" stroke="#c8ccd1" stroke-width="1.5"/>` +
		`<text x="32" y="43" font-family="Georgia,Times New Roman,serif" font-size="32" text-anchor="middle" fill="#202122">W</text></svg>`
}

func svgStackOverflow() string {
	return badgeOpen + `<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#ffffff" stroke="#e0e0e0" stroke-width="1.5"/>` +
		`<path d="M16 36v14h30V36" fill="none" stroke="#bcbbbb" stroke-width="4"/>` +
		`<g stroke="#f48024" stroke-width="4"><path d="M22 44h18"/><path d="M22.5 37.5l17.5 3.5"/><path d="M24.5 30l16 7.5"/>` +
		`<path d="M29 22l13.5 11"/><path d="M36 15.5l10 14"/></g></svg>`
}

func svgCanva() string {
	return badgeOpen + `<defs><linearGradient id="c" x1="0" y1="1" x2="1" y2="0"><stop offset="0" stop-color="#00c4cc"/><stop offset="1" stop-color="#7d2ae8"/></linearGradient></defs>` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="url(#c)"/>` +
		`<text x="32" y="44" font-family="Georgia,serif" font-style="italic" font-size="34" font-weight="700" text-anchor="middle" fill="#ffffff">C</text></svg>`
}

func svgDuolingo() string {
	return badge("#58cc02", `<circle cx="23" cy="29" r="9" fill="#ffffff"/><circle cx="41" cy="29" r="9" fill="#ffffff"/>`+
		`<circle cx="25" cy="30" r="4" fill="#1f1f1f"/><circle cx="39" cy="30" r="4" fill="#1f1f1f"/>`+
		`<path d="M27 40h10l-5 7z" fill="#ffc800"/>`)
}

func svgPayPal() string {
	return badgeOpen + `<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#ffffff" stroke="#e0e0e0" stroke-width="1.5"/>` +
		`<text x="29" y="46" font-family="Verdana,Helvetica,Arial,sans-serif" font-style="italic" font-size="36" font-weight="800" text-anchor="middle" fill="#009cde">P</text>` +
		`<text x="35" y="42" font-family="Verdana,Helvetica,Arial,sans-serif" font-style="italic" font-size="36" font-weight="800" text-anchor="middle" fill="#003087" opacity="0.9">P</text></svg>`
}

func svgEbay() string {
	l := func(x, c, ch string) string {
		return `<text x="` + x + `" y="40" font-family="Helvetica,Arial,sans-serif" font-size="19" font-weight="700" fill="` + c + `">` + ch + `</text>`
	}
	return badgeOpen + `<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#ffffff" stroke="#e0e0e0" stroke-width="1.5"/>` +
		l("9", "#e53238", "e") + l("20", "#0064d2", "b") + l("31", "#f5af02", "a") + l("42", "#86b817", "y") + `</svg>`
}

func svgAliExpress() string {
	return badge("#e43225", txt("38", "17", "#ffffff", "Ali")+
		`<path d="M18 44c8 5 20 5 28 0" fill="none" stroke="#ffffff" stroke-width="3" stroke-linecap="round"/>`)
}

func svgProton() string {
	return badgeOpen + `<defs><linearGradient id="p" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#8a6eff"/><stop offset="1" stop-color="#4d2cd6"/></linearGradient></defs>` +
		`<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="url(#p)"/>` +
		`<path d="M20 50V14h14c8 0 12 5 12 11s-4 11-12 11h-6v14z" fill="#ffffff"/><path d="M28 21h6c3 0 5 2 5 4s-2 4-5 4h-6z" fill="#6d4aff"/></svg>`
}

// svgOpenAI: black badge with a six-petal knot.
func svgOpenAI() string {
	petal := `<ellipse cx="32" cy="22" rx="7" ry="11" fill="none" stroke="#ffffff" stroke-width="3.5"/>`
	g := ""
	for _, a := range []string{"0", "60", "120", "180", "240", "300"} {
		g += `<g transform="rotate(` + a + ` 32 32)">` + petal + `</g>`
	}
	return badge("#0d0d0d", g)
}

// whiteBadge is badge on white with a hairline grey edge, for logos drawn
// in colour.
func whiteBadge(body string) string {
	return badgeOpen + `<rect x="2" y="2" width="60" height="60" rx="14" ry="14" fill="#ffffff" stroke="#e0e0e0" stroke-width="1.5"/>` + body + `</svg>`
}

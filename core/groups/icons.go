package groups

import (
	"embed"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// Real brand icons fetched once from each service's own site (its
// apple-touch-icon or favicon; Google's favicon service where the site
// refused) and bundled with the binary, normalised to PNG ≤128px. A group
// without a file here — or whose fetched icon was dark-on-transparent and
// vanished on the app's dark background — keeps its drawn badge.
// `_` after the filename means "include in this directory only".
//
//go:embed icons
var iconFS embed.FS

// IconResult is what callers get back: either bytes from disk (ICO,
// PNG, or SVG file shipped with the binary) or the inline SVG
// fallback when no file is available.
type IconResult struct {
	MIME string
	Data []byte
}

// LoadIcon returns the icon for a group. Tries embedded files in
// order of preference (.svg → .png → .ico) before falling back to
// the inline branded SVG from the registry entry.
func LoadIcon(g Group) IconResult {
	for _, ext := range []string{".svg", ".png", ".ico"} {
		data, err := iconFS.ReadFile(filepath.Join("icons", g.Key+ext))
		if err != nil {
			continue
		}
		mime := mimeForExt(ext)
		return IconResult{MIME: mime, Data: data}
	}
	return IconResult{MIME: "image/svg+xml", Data: []byte(g.Icon)}
}

// GenericSVG builds a fallback badge for a custom (user-created) group that
// has no shipped icon: the group's initials over a rounded square in its
// accent color. color may be "" — a default purple is used then.
func GenericSVG(displayName, color string) string {
	if strings.TrimSpace(color) == "" {
		color = "#6c5ce7"
	}
	return svgBranded(initialsFor(displayName), color, shade(color, 0.62), "#ffffff")
}

// shade darkens a #rrggbb colour by factor f (0..1); anything else is
// returned as is.
func shade(hex string, f float64) string {
	if len(hex) != 7 || hex[0] != '#' {
		return hex
	}
	v, err := strconv.ParseUint(hex[1:], 16, 32)
	if err != nil {
		return hex
	}
	r, g, b := float64(v>>16&0xff)*f, float64(v>>8&0xff)*f, float64(v&0xff)*f
	return fmt.Sprintf("#%02x%02x%02x", int(r), int(g), int(b))
}

// initialsFor returns up to two uppercase letters drawn from the first
// alphanumeric chars of the first two words of name.
func initialsFor(name string) string {
	var out []rune
	for _, word := range strings.Fields(name) {
		for _, r := range word {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
				out = append(out, []rune(strings.ToUpper(string(r)))[0])
				break
			}
		}
		if len(out) >= 2 {
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

func mimeForExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".ico":
		return "image/x-icon"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	}
	return "application/octet-stream"
}

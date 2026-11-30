package groups

import "testing"

func TestIconKeyForCustom(t *testing.T) {
	cases := []struct {
		name, tag string
		pats      []string
		want      string
	}{
		{"Telegram", "TELEGRAM", nil, "telegram"},          // geosite tag
		{"github", "", []string{"*.example.org"}, "github"}, // name = key
		{"My stuff", "", []string{"*.spotify.com", "*.scdn.co", "*.example.org"}, "spotify"},
		{"My stuff", "", []string{"*.spotify.com", "*.example.org", "*.example.net"}, ""}, // minority
		{"Work tools", "", []string{"*.example.org"}, ""},
		{"Telemetry", "", nil, ""},
	}
	for _, c := range cases {
		if got := IconKeyForCustom(c.name, c.tag, c.pats); got != c.want {
			t.Errorf("IconKeyForCustom(%q, %q, %v) = %q, want %q", c.name, c.tag, c.pats, got, c.want)
		}
	}
}

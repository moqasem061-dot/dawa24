package mapsurl

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Coordinates pulls a latitude and longitude out of a Google Maps link, or out
// of text that carries one (a redirect target, a page fragment, "26.55, 31.69").
//
// Order matters. A place link carries two pairs: "@lat,lng" is where the map
// was centred when the link was copied, and "!3dLAT!4dLNG" is the pin itself,
// so the pin wins. An explicit query (?q=, query=, ll=, destination=) comes
// before the viewport for the same reason.
func Coordinates(text string) (lat, lon float64, ok bool) {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > 1<<20 {
		return 0, 0, false
	}
	// Links arrive percent-encoded ("q=26.5%2C31.6") and sometimes twice over
	// inside a redirect's continue= parameter.
	for i := 0; i < 2; i++ {
		if unescaped, err := url.QueryUnescape(text); err == nil {
			text = unescaped
		}
	}
	text = normalizeDigits(text)

	for _, re := range coordPatterns {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			if lat, lon, ok := pair(m[1], m[2]); ok {
				return lat, lon, true
			}
		}
	}
	if lat, lon, ok := dms(text); ok {
		return lat, lon, true
	}
	return 0, 0, false
}

const num = `([-+]?\d{1,3}(?:\.\d+)?)`

var coordPatterns = []*regexp.Regexp{
	// The pin of a place link.
	regexp.MustCompile(`!3d` + num + `!4d` + num),
	// An explicit query or destination.
	regexp.MustCompile(`(?i)[?&](?:q|query|ll|sll|center|destination|daddr|saddr|cbll|viewpoint)=(?:loc:)?\s*` + num + `\s*,\s*` + num),
	// /maps/place/26.55,31.69 and /maps/search/26.55,+31.69 and /maps/dir/../26.5,31.6
	regexp.MustCompile(`/(?:place|search|dir)/(?:[^/?#]*/)*?` + num + `,\s*\+?` + num),
	// The viewport, last among URL forms.
	regexp.MustCompile(`@` + num + `,` + num),
	// A static map or a page fragment: [null,null,26.55,31.69] or "center=26.5,31.6".
	regexp.MustCompile(`\[null,null,` + num + `,` + num + `\]`),
	// Bare "26.55, 31.69" — what Google copies when a person taps the pin.
	regexp.MustCompile(`^\s*` + num + `\s*[,،]\s*` + num + `\s*$`),
}

// pair accepts a latitude and longitude only when both parse, are in range,
// and carry enough precision to be a place rather than a country (a link
// copied at world zoom has "@0,0" or "@26,30").
func pair(a, b string) (float64, float64, bool) {
	lat, err1 := strconv.ParseFloat(a, 64)
	lon, err2 := strconv.ParseFloat(b, 64)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 || (lat == 0 && lon == 0) {
		return 0, 0, false
	}
	if !strings.Contains(a, ".") || !strings.Contains(b, ".") {
		return 0, 0, false
	}
	return lat, lon, true
}

var dmsRe = regexp.MustCompile(`(\d{1,3})°\s*(\d{1,2})['′]\s*(\d{1,2}(?:\.\d+)?)["″]?\s*([NS])[\s,]+(\d{1,3})°\s*(\d{1,2})['′]\s*(\d{1,2}(?:\.\d+)?)["″]?\s*([EW])`)

// dms reads 26°33'40.2"N 31°41'42.3"E, the form Google shows on a pin.
func dms(text string) (float64, float64, bool) {
	m := dmsRe.FindStringSubmatch(text)
	if m == nil {
		return 0, 0, false
	}
	conv := func(d, mi, s, hemi string) float64 {
		dv, _ := strconv.ParseFloat(d, 64)
		mv, _ := strconv.ParseFloat(mi, 64)
		sv, _ := strconv.ParseFloat(s, 64)
		v := dv + mv/60 + sv/3600
		if hemi == "S" || hemi == "W" {
			v = -v
		}
		return v
	}
	lat, lon := conv(m[1], m[2], m[3], m[4]), conv(m[5], m[6], m[7], m[8])
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return 0, 0, false
	}
	return lat, lon, true
}

// normalizeDigits turns Arabic-Indic digits and the Arabic decimal separator
// into ASCII, so a link pasted from an Arabic keyboard still parses.
func normalizeDigits(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= '٠' && r <= '٩':
			b.WriteRune('0' + (r - '٠'))
		case r >= '۰' && r <= '۹':
			b.WriteRune('0' + (r - '۰'))
		case r == '٫':
			b.WriteRune('.')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// IsShortLink reports whether a link is a Google short link, which carries no
// coordinates until it is followed.
func IsShortLink(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "maps.app.goo.gl" || (host == "goo.gl" && strings.HasPrefix(u.Path, "/maps"))
}

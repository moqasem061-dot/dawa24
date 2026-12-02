package layouts

import "strings"

// whatsAppLink turns the admin's WhatsApp setting into a wa.me link. The
// setting has been stored both as a bare number ("201065397000") and as a full
// link ("https://wa.me/201065397000"), so the footer used to print
// "https://wa.me/https://wa.me/...". Only the digits are kept, and a local
// Egyptian number ("010...") gets the country code.
func whatsAppLink(setting string) string {
	v := strings.TrimSpace(setting)
	if i := strings.LastIndex(v, "/"); i >= 0 {
		v = v[i+1:]
	}
	if i := strings.IndexAny(v, "?#"); i >= 0 {
		v = v[:i]
	}
	var digits strings.Builder
	for _, r := range v {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d := strings.TrimPrefix(digits.String(), "00")
	if strings.HasPrefix(d, "0") {
		d = "20" + d[1:]
	}
	if d == "" {
		return ""
	}
	return "https://wa.me/" + d
}

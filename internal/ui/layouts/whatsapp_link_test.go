package layouts

import "testing"

func TestWhatsAppLink(t *testing.T) {
	for in, want := range map[string]string{
		"201065397000":                    "https://wa.me/201065397000",
		"https://wa.me/201065397000":      "https://wa.me/201065397000",
		"wa.me/201065397000?text=hi":      "https://wa.me/201065397000",
		"+20 106 539 7000":                "https://wa.me/201065397000",
		"00201065397000":                  "https://wa.me/201065397000",
		"01065397000":                     "https://wa.me/201065397000",
		"https://api.whatsapp.com/send/x": "",
		"":                                "",
	} {
		if got := whatsAppLink(in); got != want {
			t.Errorf("whatsAppLink(%q) = %q, want %q", in, got, want)
		}
	}
}

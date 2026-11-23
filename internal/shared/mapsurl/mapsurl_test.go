package mapsurl

import "testing"

func TestClean(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"https://maps.app.goo.gl/AbCdEf123", "https://maps.app.goo.gl/AbCdEf123"},
		{" https://www.google.com/maps/place/Cairo ", "https://www.google.com/maps/place/Cairo"},
		{"https://goo.gl/maps/xyz", "https://goo.gl/maps/xyz"},
		{"https://maps.google.com/?q=30.0,31.2", "https://maps.google.com/?q=30.0,31.2"},
		{"javascript:alert(1)", ""},
		{"http://www.google.com/maps/place/x", ""},
		{"https://evil.example/maps", ""},
		{"https://www.google.com.evil.example/maps", ""},
		{"https://www.google.com/url?q=https://evil.example", ""},
		{"https://goo.gl/evil", ""},
		{"https://user:pw@www.google.com/maps", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := Clean(c.in); got != c.want {
			t.Errorf("Clean(%q) = %q; want %q", c.in, got, c.want)
		}
	}
}

package mapsurl

import (
	"math"
	"testing"
)

func TestCoordinates(t *testing.T) {
	cases := []struct {
		name     string
		in       string
		lat, lon float64
		ok       bool
	}{
		{"query", "https://maps.google.com/?q=26.5569,31.6948", 26.5569, 31.6948, true},
		{"encoded query", "https://www.google.com/maps?q=26.5569%2C31.6948", 26.5569, 31.6948, true},
		{"api query", "https://www.google.com/maps/search/?api=1&query=26.5569,31.6948", 26.5569, 31.6948, true},
		{"pin beats viewport", "https://www.google.com/maps/place/Sohag/@26.50,31.60,14z/data=!3m1!4b1!4m6!3m5!1s0x0:0x0!8m2!3d26.5569!4d31.6948", 26.5569, 31.6948, true},
		{"viewport only", "https://www.google.com/maps/@26.5569,31.6948,17z", 26.5569, 31.6948, true},
		{"place coords", "https://www.google.com/maps/place/26.5569,31.6948", 26.5569, 31.6948, true},
		{"search coords", "https://www.google.com/maps/search/26.5569,+31.6948?entry=tts", 26.5569, 31.6948, true},
		{"bare pair", "26.5569, 31.6948", 26.5569, 31.6948, true},
		{"arabic digits", "٢٦٫٥٥٦٩، ٣١٫٦٩٤٨", 26.5569, 31.6948, true},
		{"dms", `26°33'24.8"N 31°41'41.3"E`, 26.556889, 31.694806, true},
		{"consent continue", "https://consent.google.com/m?continue=https://www.google.com/maps/place/x/data%3D!3d26.5569!4d31.6948", 26.5569, 31.6948, true},
		{"world zoom", "https://www.google.com/maps/@0,0,2z", 0, 0, false},
		{"integers only", "https://www.google.com/maps/@26,31,6z", 0, 0, false},
		{"name only", "https://www.google.com/maps/place/Sohag+Pharmacy", 0, 0, false},
		{"empty", "", 0, 0, false},
	}
	for _, c := range cases {
		lat, lon, ok := Coordinates(c.in)
		if ok != c.ok {
			t.Errorf("%s: ok = %v, want %v (got %f,%f)", c.name, ok, c.ok, lat, lon)
			continue
		}
		if ok && (math.Abs(lat-c.lat) > 1e-5 || math.Abs(lon-c.lon) > 1e-5) {
			t.Errorf("%s: got %f,%f want %f,%f", c.name, lat, lon, c.lat, c.lon)
		}
	}
}

func TestIsShortLink(t *testing.T) {
	if !IsShortLink("https://maps.app.goo.gl/AbC123") || !IsShortLink("https://goo.gl/maps/xyz") {
		t.Fatal("short links not recognised")
	}
	if IsShortLink("https://www.google.com/maps/place/x") || IsShortLink("https://goo.gl/evil") {
		t.Fatal("long or foreign link taken for a short link")
	}
}

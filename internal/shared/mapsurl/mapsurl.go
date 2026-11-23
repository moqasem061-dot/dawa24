// Package mapsurl validates the Google Maps links tenants attach to branches.
//
// A branch's maps link is shown to other tenants (a supplier's delivery card
// renders the pharmacy's link as a "Directions" button), so it must not be an
// arbitrary URL: only https links to a Google Maps host are accepted.
package mapsurl

import (
	"net/url"
	"strings"
)

// Clean returns raw trimmed when it is an https Google Maps link, and "" for
// anything else (other schemes, other hosts, credentials in the URL).
func Clean(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" {
		return ""
	}
	if !allowed(strings.ToLower(u.Hostname()), u.Path) {
		return ""
	}
	return raw
}

func allowed(host, path string) bool {
	switch host {
	case "maps.app.goo.gl", "maps.google.com", "maps.google.com.eg":
		return true
	case "goo.gl":
		return strings.HasPrefix(path, "/maps")
	case "google.com", "www.google.com", "google.com.eg", "www.google.com.eg":
		return path == "/maps" || strings.HasPrefix(path, "/maps/") || strings.HasPrefix(path, "/maps?")
	}
	return false
}

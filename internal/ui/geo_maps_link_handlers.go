package ui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/shared/mapsurl"
)

// Resolving a pasted Google Maps link to coordinates.
//
// A full link carries its coordinates and the browser reads them itself. A
// short link (maps.app.goo.gl/…) carries none until it is followed, and the
// browser cannot follow it (no CORS on Google's redirect), so the server does —
// but only through Google's own hosts: every hop is checked against
// mapsurl.Clean before it is requested, so the endpoint cannot be pointed at
// an internal address or anyone else's site.

const (
	mapsLinkMaxHops = 6
	mapsLinkTimeout = 8 * time.Second
	mapsLinkMaxBody = 1 << 20
)

var mapsLinkClient = &http.Client{
	Timeout: mapsLinkTimeout,
	// Redirects are followed by hand so each hop can be checked first.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// errMapsLinkNoCoords means the link was followed to the end and named a place
// without coordinates; the person is asked to drop the pin instead.
var errMapsLinkNoCoords = errors.New("maps link has no coordinates")

// GeoMapsLinkJSON answers GET /geo/maps-link?url=… with {"lat":…,"lon":…}.
func (h *UIHandler) GeoMapsLinkJSON(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")

	raw := strings.TrimSpace(r.URL.Query().Get("url"))
	if lat, lon, ok := mapsurl.Coordinates(raw); ok {
		writeMapsLink(w, http.StatusOK, map[string]any{"lat": lat, "lon": lon})
		return
	}
	if mapsurl.Clean(raw) == "" {
		writeMapsLink(w, http.StatusUnprocessableEntity, map[string]any{
			"error": "الرابط ليس رابط خرائط Google. افتح الموقع في خرائط Google ثم انسخ الرابط من زر المشاركة.",
		})
		return
	}

	lat, lon, err := resolveMapsLink(r.Context(), raw)
	if err != nil {
		if !errors.Is(err, errMapsLinkNoCoords) {
			h.log.WarnContext(r.Context(), "maps link not resolved", "error", err)
		}
		writeMapsLink(w, http.StatusUnprocessableEntity, map[string]any{
			"error": "تعذّر استخراج الإحداثيات من هذا الرابط. في خرائط Google اضغط مطولاً على موقعك لإسقاط دبوس، ثم شارك الرابط أو انسخ الإحداثيات والصقها هنا.",
		})
		return
	}
	writeMapsLink(w, http.StatusOK, map[string]any{"lat": lat, "lon": lon})
}

func writeMapsLink(w http.ResponseWriter, status int, body map[string]any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// resolveMapsLink follows a Google Maps link through Google's hosts until a
// hop names coordinates, then reads the final page as a last resort.
func resolveMapsLink(ctx context.Context, raw string) (float64, float64, error) {
	current := raw
	for hop := 0; hop < mapsLinkMaxHops; hop++ {
		if mapsurl.Clean(current) == "" {
			return 0, 0, errors.New("redirect left Google Maps")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, current, nil)
		if err != nil {
			return 0, 0, err
		}
		// A browser-like request gets the same redirect a phone would.
		req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; Dawa24 location helper)")
		req.Header.Set("Accept-Language", "ar,en;q=0.8")
		resp, err := mapsLinkClient.Do(req)
		if err != nil {
			return 0, 0, err
		}

		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			_ = resp.Body.Close()
			next, err := resp.Request.URL.Parse(resp.Header.Get("Location"))
			if err != nil {
				return 0, 0, err
			}
			// The redirect target often names the coordinates already, and a
			// consent page carries the real link in continue= — both are read
			// without requesting them.
			if lat, lon, ok := mapsurl.Coordinates(next.String()); ok {
				return lat, lon, nil
			}
			if strings.EqualFold(next.Hostname(), "consent.google.com") {
				if cont := next.Query().Get("continue"); cont != "" {
					next, err = url.Parse(cont)
					if err != nil {
						return 0, 0, err
					}
				}
			}
			current = next.String()
			continue
		}

		body, err := io.ReadAll(io.LimitReader(resp.Body, mapsLinkMaxBody))
		_ = resp.Body.Close()
		if err != nil {
			return 0, 0, err
		}
		if lat, lon, ok := mapsurl.Coordinates(resp.Request.URL.String()); ok {
			return lat, lon, nil
		}
		if lat, lon, ok := coordinatesInPage(string(body)); ok {
			return lat, lon, nil
		}
		return 0, 0, errMapsLinkNoCoords
	}
	return 0, 0, errors.New("too many redirects")
}

// coordinatesInPage looks for the pin in a Maps page: the og:image static map
// names it as center=LAT%2CLNG, and the inline state as [null,null,LAT,LNG].
func coordinatesInPage(body string) (float64, float64, bool) {
	for _, marker := range []string{"center=", "!3d", "[null,null,"} {
		idx := strings.Index(body, marker)
		if idx < 0 {
			continue
		}
		end := idx + 200
		if end > len(body) {
			end = len(body)
		}
		start := idx - 1
		if start < 0 {
			start = 0
		}
		snippet := body[start:end]
		if marker == "center=" {
			snippet = "?" + body[idx:end]
		}
		if lat, lon, ok := mapsurl.Coordinates(snippet); ok {
			return lat, lon, true
		}
	}
	return 0, 0, false
}

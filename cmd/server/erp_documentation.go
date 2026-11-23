package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"net/http"

	"github.com/go-chi/chi/v5"
	erpdocs "github.com/moqasem061-dot/dawa24/docs/erp-api"
	"github.com/moqasem061-dot/dawa24/internal/platform/erpgate"
)

// mountERPDocumentation serves the ERP API reference page at /documentation.
//
// The page is a static, self-contained document (docs/erp-api/index.html) that
// builds its code samples in the browser, so it cannot live under the site's
// nonce + Trusted Types policy. It gets its own policy instead: scripts and
// <style> blocks only with this response's nonce, Google Fonts, no network
// access from scripts, no framing. Like the integrations screens, it returns
// 404 while the runtime ERP switch is off.
func mountERPDocumentation(r chi.Router) {
	h := func(w http.ResponseWriter, req *http.Request) {
		if !erpgate.Enabled(req.Context()) {
			http.NotFound(w, req)
			return
		}
		var buf [16]byte
		_, _ = rand.Read(buf[:])
		nonce := base64.RawStdEncoding.EncodeToString(buf[:])

		page := bytes.ReplaceAll(erpdocs.Page, []byte("<style>"), []byte(`<style nonce="`+nonce+`">`))
		page = bytes.ReplaceAll(page, []byte("<script>"), []byte(`<script nonce="`+nonce+`">`))

		hd := w.Header()
		hd.Set("Content-Type", "text/html; charset=utf-8")
		hd.Set("Cache-Control", "no-cache")
		hd.Set("Content-Security-Policy",
			"default-src 'none'; "+
				"script-src 'nonce-"+nonce+"'; "+
				"style-src 'nonce-"+nonce+"' https://fonts.googleapis.com; "+
				"style-src-attr 'unsafe-inline'; "+
				"font-src https://fonts.gstatic.com; "+
				"img-src 'self' data:; "+
				"connect-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		_, _ = w.Write(page)
	}
	r.Get("/documentation", h)
	r.Get("/documentation/", h)
}

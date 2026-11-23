package main

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/moqasem061-dot/dawa24/internal/platform/erpgate"
)

func TestERPDocumentationPage(t *testing.T) {
	erpgate.SetDeployment(true)
	r := chi.NewRouter()
	mountERPDocumentation(r)

	for _, path := range []string{"/documentation", "/documentation/"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("%s: content type %q", path, ct)
		}
		csp := rec.Header().Get("Content-Security-Policy")
		m := regexp.MustCompile(`script-src 'nonce-([^']+)'`).FindStringSubmatch(csp)
		if m == nil {
			t.Fatalf("%s: no script nonce in CSP %q", path, csp)
		}
		body := rec.Body.String()
		if !strings.Contains(body, `<script nonce="`+m[1]+`">`) || !strings.Contains(body, `<style nonce="`+m[1]+`">`) {
			t.Fatalf("%s: inline script/style do not carry the CSP nonce", path)
		}
		if strings.Contains(body, "<script>") || strings.Contains(body, "<style>") {
			t.Fatalf("%s: an inline block was left without a nonce", path)
		}
	}
}

func TestERPDocumentationPageOffWhenDeploymentOff(t *testing.T) {
	erpgate.SetDeployment(false)
	t.Cleanup(func() { erpgate.SetDeployment(true) })
	r := chi.NewRouter()
	mountERPDocumentation(r)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/documentation", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d, want 404", rec.Code)
	}
}

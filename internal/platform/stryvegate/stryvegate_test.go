package stryvegate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/platform/features"
)

func TestEnabledNeedsBothSwitches(t *testing.T) {
	for _, tc := range []struct {
		name     string
		deployed bool
		flag     bool
		want     bool
	}{
		{"both off", false, false, false},
		{"deployed, flag off", true, false, false},
		{"flag on, not deployed", false, true, false},
		{"both on", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restore := features.SetGlobal(features.NewStatic(map[string]bool{features.KeyStryveEnabled: tc.flag}))
			defer restore()
			SetDeployment(tc.deployed)
			defer SetDeployment(false)
			if got := Enabled(context.Background()); got != tc.want {
				t.Fatalf("Enabled = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDefaultsToOff(t *testing.T) {
	SetDeployment(false)
	if DeploymentEnabled() {
		t.Fatal("deployment switch must default to off")
	}
}

func TestRequireEnabledAnswers404WhenOff(t *testing.T) {
	restore := features.SetGlobal(features.NewStatic(map[string]bool{features.KeyStryveEnabled: true}))
	defer restore()
	defer SetDeployment(false)
	h := RequireEnabled(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))

	SetDeployment(false)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("off: status = %d, want 404", rec.Code)
	}
	SetDeployment(true)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("on: status = %d, want 204", rec.Code)
	}
	// Flipping the runtime flag takes effect on the next request.
	restore()
	restore2 := features.SetGlobal(features.NewStatic(map[string]bool{features.KeyStryveEnabled: false}))
	defer restore2()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("flag off: status = %d, want 404", rec.Code)
	}
}

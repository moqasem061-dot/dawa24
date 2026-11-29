package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStryveCallbackCSRFExemptionIsExact(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	for _, tc := range []struct {
		path string
		want int
	}{{"/webhooks/stryve/token", 204}, {"/webhooks/stryve", 403}, {"/webhooks/stryveevil/token", 403}, {"/vendor/settings/payments/stryve/callback", 403}} {
		w := httptest.NewRecorder()
		CSRF(true)(next).ServeHTTP(w, httptest.NewRequest("POST", tc.path, nil))
		if w.Code != tc.want {
			t.Fatalf("%s status=%d", tc.path, w.Code)
		}
	}
}

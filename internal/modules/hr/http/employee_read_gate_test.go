package http_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/hr"
	hrHttp "github.com/moqasem061-dot/dawa24/internal/modules/hr/http"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

func routerFor(perms ...string) http.Handler {
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			ctx := authctx.WithActor(req.Context(), authctx.Actor{UserID: 9, OrganizationID: 1, Permissions: perms})
			next.ServeHTTP(w, req.WithContext(database.WithTenant(ctx, 1)))
		})
	})
	hrHttp.NewHandler(hr.NewService(happyRepo{}, log), log).RegisterRoutes(r)
	return r
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil))
	return rec
}

// Audit M10: reading the employee records needs the team view permission, and
// pay is shown only to those who manage the team or HR.
func TestEmployeeReadsAreGatedAndSalaryIsMasked(t *testing.T) {
	paths := []string{"/api/v1/hr/employees/1", "/api/v1/hr/employees", "/api/v1/hr/work-times"}

	t.Run("a member with no team permission is refused", func(t *testing.T) {
		h := routerFor("pharmacy.dashboard.view")
		for _, p := range paths {
			if rec := get(h, p); rec.Code != http.StatusForbidden {
				t.Errorf("GET %s = %d, want 403", p, rec.Code)
			}
		}
	})

	t.Run("a viewer sees colleagues without their pay", func(t *testing.T) {
		h := routerFor("pharmacy.team.view")
		rec := get(h, "/api/v1/hr/employees/1")
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `"base_salary":"0.00"`) || strings.Contains(rec.Body.String(), "5000") {
			t.Fatalf("salary leaked to a viewer: %s", rec.Body.String())
		}
	})

	t.Run("a team manager sees the pay", func(t *testing.T) {
		rec := get(routerFor("pharmacy.team.view", "pharmacy.team.update"), "/api/v1/hr/employees/1")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "5000.00") {
			t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
		}
	})
}

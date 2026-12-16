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

	"github.com/moqasem061-dot/dawa24/internal/modules/org"
	orgHttp "github.com/moqasem061-dot/dawa24/internal/modules/org/http"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/httpx"
)

// takeoverRepo is an organization with a manager (user 1, the caller), the
// owner (user 5) and an employee (user 6), and a recorder for writes.
type takeoverRepo struct {
	happyRepo
	writes *[]string
}

func (r takeoverRepo) ListMembersByOrg(_ context.Context, orgID int64) ([]*org.Member, error) {
	return []*org.Member{
		{ID: 1, OrganizationID: orgID, UserID: 1, RoleID: 1, RoleKey: "manager"},
		{ID: 5, OrganizationID: orgID, UserID: 5, RoleID: 2, RoleKey: "org_owner"},
		{ID: 6, OrganizationID: orgID, UserID: 6, RoleID: 1, RoleKey: "manager"},
	}, nil
}
func (r takeoverRepo) AddMember(_ context.Context, m *org.Member) error {
	*r.writes = append(*r.writes, "add")
	m.ID = 9
	return nil
}
func (r takeoverRepo) UpdateMember(context.Context, int64, int64, org.MemberPatch) error {
	*r.writes = append(*r.writes, "update")
	return nil
}
func (r takeoverRepo) UpdateMemberRole(context.Context, int64, int64, string) error {
	*r.writes = append(*r.writes, "update-role")
	return nil
}
func (r takeoverRepo) RemoveMember(context.Context, int64, int64) error {
	*r.writes = append(*r.writes, "remove")
	return nil
}

// A manager (not staff, not owner) holding only team management.
func managerRouter(repo org.Repository) http.Handler {
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	r := chi.NewRouter()
	r.Use(httpx.RequestID, httpx.Recover(log), httpx.Locale)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			actor := authctx.Actor{UserID: 1, OrganizationID: 1, Role: "manager", Permissions: []string{"pharmacy.team.view", "pharmacy.team.create", "pharmacy.team.update", "pharmacy.team.delete"}}
			ctx := database.WithTenant(authctx.WithActor(req.Context(), actor), 1)
			next.ServeHTTP(w, req.WithContext(ctx))
		})
	})
	orgHttp.NewHandler(org.NewService(repo, log), log).RegisterRoutes(r)
	return r
}

// Audit H6: the members JSON API refuses what the web team screens refuse.
func TestMembersAPIRefusesOwnerTakeover(t *testing.T) {
	tests := []struct {
		name, method, path, body string
		want                     int
	}{
		{"manager makes themselves owner by key", http.MethodPut, "/api/v1/org/organizations/1/members/1", `{"role":"org_owner"}`, http.StatusForbidden},
		{"manager makes themselves owner by role id", http.MethodPut, "/api/v1/org/organizations/1/members/1", `{"role":"2"}`, http.StatusForbidden},
		{"role above the caller's own", http.MethodPut, "/api/v1/org/organizations/1/members/6", `{"role":"finance"}`, http.StatusForbidden},
		{"role that does not exist", http.MethodPut, "/api/v1/org/organizations/1/members/6", `{"role":"god"}`, http.StatusUnprocessableEntity},
		{"edit the owner's membership", http.MethodPut, "/api/v1/org/organizations/1/members/5", `{"role":"manager"}`, http.StatusForbidden},
		{"add someone as owner", http.MethodPost, "/api/v1/org/organizations/1/members", `{"user_id":7,"role_id":2}`, http.StatusForbidden},
		{"add someone with a higher role", http.MethodPost, "/api/v1/org/organizations/1/members", `{"user_id":7,"role":"finance"}`, http.StatusForbidden},
		{"upsert over the owner via add", http.MethodPost, "/api/v1/org/organizations/1/members", `{"user_id":5,"role_id":1}`, http.StatusForbidden},
		{"remove the owner", http.MethodDelete, "/api/v1/org/organizations/1/members/5", "", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var writes []string
			router := managerRouter(takeoverRepo{writes: &writes})
			var body io.Reader
			if tt.body != "" {
				body = strings.NewReader(tt.body)
			}
			req := httptest.NewRequestWithContext(context.Background(), tt.method, tt.path, body)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tt.want {
				t.Fatalf("status %d, want %d (%s)", rec.Code, tt.want, rec.Body.String())
			}
			if len(writes) != 0 {
				t.Fatalf("a refused request still wrote: %v", writes)
			}
		})
	}
}

// What the manager may do still works: grant a role they hold themselves.
func TestMembersAPIAllowsLowerRole(t *testing.T) {
	var writes []string
	router := managerRouter(takeoverRepo{writes: &writes})
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/org/organizations/1/members/6", strings.NewReader(`{"role":"manager"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(writes) != 1 {
		t.Fatalf("status %d writes %v: %s", rec.Code, writes, rec.Body.String())
	}
}

type capturingOrgRepo struct {
	takeoverRepo
	created *org.Organization
}

func (r *capturingOrgRepo) CreateOrganization(_ context.Context, o *org.Organization) error {
	o.ID = 11
	r.created = o
	return nil
}

// Audit L12: self-service registration ignores the caller's credit limit and
// payment terms, and refuses platform staff.
func TestRegisterOrgIgnoresFinancialFields(t *testing.T) {
	var writes []string
	repo := &capturingOrgRepo{takeoverRepo: takeoverRepo{writes: &writes}}
	router := managerRouter(repo)
	body := `{"legal_name":"Al-Amal","commercial_register":"CR-101","type":"customer","credit_limit":"99999999.00","payment_terms_days":365}`
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/org/organizations", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if repo.created == nil || !repo.created.CreditLimit.IsZero() || repo.created.PaymentTermsDays != 0 {
		t.Fatalf("financial fields reached the new organization: %+v", repo.created)
	}
	if len(writes) != 1 || writes[0] != "add" {
		t.Fatalf("the creator was not made a member: %v", writes)
	}
}

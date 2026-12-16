package org

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// Audit H6: the members JSON API runs through these, so a manager holding
// team.update cannot take the company.

func guardFixture() (*Service, *mockOrgRepo) {
	repo := newMockOrgRepo()
	repo.nextID = 100
	repo.roles = []*Role{
		{ID: 1, OrganizationID: 1, Key: "org_owner", IsOwner: true},
		{ID: 2, OrganizationID: 1, Key: "manager", Permissions: []string{"pharmacy.team.view", "pharmacy.team.update"}},
		{ID: 3, OrganizationID: 1, Key: "pharmacist", Permissions: []string{"pharmacy.order.view"}},
		{ID: 4, OrganizationID: 1, Key: "finance", Permissions: []string{"pharmacy.finance.manage"}},
		{ID: 9, OrganizationID: 2, Key: "other_company_role"},
	}
	ownerRole, mgrRole, pharmRole := int64(1), int64(2), int64(3)
	repo.members[1] = []*Member{
		{ID: 10, OrganizationID: 1, UserID: 1, RoleKey: "org_owner", OrgRoleID: &ownerRole},
		{ID: 11, OrganizationID: 1, UserID: 2, RoleKey: "manager", OrgRoleID: &mgrRole},
		{ID: 12, OrganizationID: 1, UserID: 3, RoleKey: "pharmacist", OrgRoleID: &pharmRole},
		// An owner known only through the flagged role, not the legacy key.
		{ID: 13, OrganizationID: 1, UserID: 4, RoleKey: "custom", OrgRoleID: &ownerRole},
	}
	repo.members[2] = []*Member{{ID: 20, OrganizationID: 2, UserID: 50, RoleKey: "org_owner"}}
	return NewService(repo, slog.New(slog.NewTextHandler(io.Discard, nil))), repo
}

func managerActor() authctx.Actor {
	a := authctx.Actor{UserID: 2, OrganizationID: 1, Scope: "pharmacy"}
	a.Grants([]string{"pharmacy.team.view", "pharmacy.team.update", "pharmacy.team.create", "pharmacy.team.delete", "pharmacy.order.view"})
	return a
}

func wantKind(t *testing.T, err error, kind apperr.Kind) {
	t.Helper()
	if kind == "" {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return
	}
	if err == nil {
		t.Fatalf("expected %s error, got nil", kind)
	}
	if got := apperr.KindOf(err); got != kind {
		t.Fatalf("error kind %s, want %s (%v)", got, kind, err)
	}
}

func TestUpdateMemberRoleGuarded(t *testing.T) {
	owner := authctx.Actor{UserID: 1, OrganizationID: 1, IsOwner: true}
	cases := []struct {
		name   string
		actor  authctx.Actor
		userID int64
		role   string
		want   apperr.Kind
	}{
		{"manager promotes self to owner by key", managerActor(), 2, "org_owner", apperr.KindForbidden},
		{"manager promotes self to owner by role id", managerActor(), 2, "1", apperr.KindForbidden},
		{"manager uses legacy org_admin key", managerActor(), 2, "org_admin", apperr.KindForbidden},
		{"manager demotes the owner", managerActor(), 1, "pharmacist", apperr.KindForbidden},
		{"manager demotes a role-flagged owner", managerActor(), 4, "pharmacist", apperr.KindForbidden},
		{"manager grants a role above own authority", managerActor(), 3, "finance", apperr.KindForbidden},
		{"role from another company", managerActor(), 3, "9", apperr.KindValidation},
		{"unknown role key", managerActor(), 3, "superuser", apperr.KindValidation},
		{"empty role", managerActor(), 3, "", apperr.KindValidation},
		{"target not a member", managerActor(), 77, "pharmacist", apperr.KindNotFound},
		{"manager grants a role within authority", managerActor(), 3, "manager", ""},
		{"owner grants any non-owner role", owner, 3, "finance", ""},
		{"owner cannot hand out ownership here", owner, 3, "org_owner", apperr.KindForbidden},
		{"staff cannot hand out ownership here", authctx.Actor{UserID: 900, IsStaff: true}, 3, "1", apperr.KindForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo := guardFixture()
			err := svc.UpdateMemberRoleGuarded(context.Background(), tc.actor, 1, tc.userID, tc.role)
			wantKind(t, err, tc.want)
			if tc.want == "" {
				for _, m := range repo.members[1] {
					if m.UserID == tc.userID && m.RoleKey != tc.role {
						t.Fatalf("role_key %q, want %q", m.RoleKey, tc.role)
					}
				}
			}
		})
	}
}

func TestAddMemberGuarded(t *testing.T) {
	cases := []struct {
		name   string
		userID int64
		role   string
		want   apperr.Kind
	}{
		{"add a new user as owner by key", 60, "org_owner", apperr.KindForbidden},
		{"add a new user as owner by role id", 60, "1", apperr.KindForbidden},
		{"re-add the owner with a lower role (upsert demotion)", 1, "pharmacist", apperr.KindForbidden},
		{"add with a role above own authority", 60, "finance", apperr.KindForbidden},
		{"add another company's member", 50, "pharmacist", apperr.KindConflict},
		{"add with an unknown role", 60, "999", apperr.KindValidation},
		{"add a new pharmacist", 60, "3", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo := guardFixture()
			m, err := svc.AddMemberGuarded(context.Background(), managerActor(), 1, tc.userID, tc.role)
			wantKind(t, err, tc.want)
			if tc.want == "" {
				if m.RoleKey != "pharmacist" || m.OrgRoleID == nil || *m.OrgRoleID != 3 {
					t.Fatalf("member written with role %q/%v", m.RoleKey, m.OrgRoleID)
				}
				if len(repo.members[1]) != 5 {
					t.Fatalf("member not added")
				}
			}
		})
	}
}

func TestRemoveMemberGuarded(t *testing.T) {
	cases := []struct {
		name   string
		userID int64
		want   apperr.Kind
	}{
		{"remove the owner by key", 1, apperr.KindForbidden},
		{"remove a role-flagged owner", 4, apperr.KindForbidden},
		{"remove a non-member", 77, apperr.KindNotFound},
		{"remove a pharmacist", 3, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo := guardFixture()
			err := svc.RemoveMemberGuarded(context.Background(), managerActor(), 1, tc.userID)
			wantKind(t, err, tc.want)
			stillThere := false
			for _, m := range repo.members[1] {
				if m.UserID == tc.userID {
					stillThere = true
				}
			}
			if tc.want == "" && stillThere {
				t.Fatal("member was not removed")
			}
			if tc.want == apperr.KindForbidden && !stillThere {
				t.Fatal("owner was removed")
			}
		})
	}
}

// Audit L12: self-service registration makes the caller the owner and ignores
// the financial terms the caller sent.
func TestRegisterOrganizationForCreator(t *testing.T) {
	in := RegisterOrgInput{
		LegalName: "Al-Amal", CommercialRegister: "CR-101", Type: TypeCustomer,
		CreditLimit: money.MustParse("1000000.00"), PaymentTermsDays: 365,
	}
	cases := []struct {
		name    string
		userID  int64
		isStaff bool
		want    apperr.Kind
	}{
		{"new account founds a company", 70, false, ""},
		{"member of another company", 50, false, apperr.KindConflict},
		{"platform staff", 900, true, apperr.KindForbidden},
		{"anonymous", 0, false, apperr.KindUnauthorized},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo := guardFixture()
			o, err := svc.RegisterOrganizationForCreator(context.Background(), tc.userID, tc.isStaff, in)
			wantKind(t, err, tc.want)
			if tc.want != "" {
				return
			}
			if !o.CreditLimit.IsZero() || o.PaymentTermsDays != 0 {
				t.Fatalf("caller-supplied terms kept: credit %s, days %d", o.CreditLimit, o.PaymentTermsDays)
			}
			ms := repo.members[o.ID]
			if len(ms) != 1 || ms[0].UserID != tc.userID || ms[0].RoleKey != "org_owner" {
				t.Fatalf("creator is not the owner: %+v", ms)
			}
		})
	}
}

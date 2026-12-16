package ui

import (
	"reflect"
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
)

// Audit L10: a role editor grants only what they hold.
func TestGrantablePermissions(t *testing.T) {
	manager := authctx.Actor{Permissions: []string{"pharmacy.team.view", "pharmacy.team.update", "pharmacy.role.update"}}
	owner := authctx.Actor{IsOwner: true}
	staff := authctx.Actor{IsStaff: true}
	req := []string{"pharmacy.team.view", "pharmacy.finance.manage", "pharmacy.team.view", "", "pharmacy.team.update"}

	tests := []struct {
		name  string
		actor authctx.Actor
		want  []string
	}{
		{"manager is cut to own grant, duplicates and blanks dropped", manager, []string{"pharmacy.team.view", "pharmacy.team.update"}},
		{"owner is unbounded", owner, req},
		{"staff is unbounded", staff, req},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := grantablePermissions(tt.actor, req); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEditedPermissionsKeepsWhatTheEditorCannotTouch(t *testing.T) {
	manager := authctx.Actor{Permissions: []string{"pharmacy.team.view", "pharmacy.team.update"}}
	existing := []string{"pharmacy.team.view", "pharmacy.finance.manage"}

	// The manager asks for team.update and for admin powers; they get only the
	// first, and the finance grant they cannot manage stays on the role.
	got := editedPermissions(manager, existing, []string{"pharmacy.team.update", "pharmacy.admin.everything"})
	want := []string{"pharmacy.team.update", "pharmacy.finance.manage"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	// Dropping a permission they do hold works.
	got = editedPermissions(manager, existing, nil)
	if !reflect.DeepEqual(got, []string{"pharmacy.finance.manage"}) {
		t.Fatalf("got %v", got)
	}

	// The owner replaces the list outright.
	got = editedPermissions(authctx.Actor{IsOwner: true}, existing, []string{"x"})
	if !reflect.DeepEqual(got, []string{"x"}) {
		t.Fatalf("owner got %v", got)
	}
}

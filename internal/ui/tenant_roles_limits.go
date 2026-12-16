package ui

import "github.com/moqasem061-dot/dawa24/internal/platform/authctx"

// A role editor hands out only authority they hold themselves (audit L10).
// Without this, anyone holding the role-update permission could write a role
// with every permission in the company and then give it to themselves. The
// owner, and platform staff acting on a tenant, are not bounded: they can
// already do everything.

func boundedByOwnGrant(actor authctx.Actor) bool {
	return !actor.IsOwner && !actor.IsStaff
}

// grantablePermissions keeps the requested permissions the editor holds.
func grantablePermissions(actor authctx.Actor, requested []string) []string {
	if !boundedByOwnGrant(actor) {
		return requested
	}
	kept := make([]string, 0, len(requested))
	seen := make(map[string]bool, len(requested))
	for _, p := range requested {
		if p != "" && !seen[p] && actor.Can(p) {
			seen[p] = true
			kept = append(kept, p)
		}
	}
	return kept
}

// editedPermissions is the permission list an update leaves on a role. The
// editor changes only permissions they hold: what they request is cut down to
// their own grant, and permissions the role already had that they do not hold
// stay as they were, so editing a role cannot quietly strip authority the
// editor has no right to remove either.
func editedPermissions(actor authctx.Actor, existing, requested []string) []string {
	kept := grantablePermissions(actor, requested)
	if !boundedByOwnGrant(actor) {
		return kept
	}
	seen := make(map[string]bool, len(kept))
	for _, p := range kept {
		seen[p] = true
	}
	for _, p := range existing {
		if p != "" && !seen[p] && !actor.Can(p) {
			seen[p] = true
			kept = append(kept, p)
		}
	}
	return kept
}

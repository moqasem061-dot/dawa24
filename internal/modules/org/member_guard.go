package org

import (
	"context"
	"strconv"
	"strings"

	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
)

// Guarded team changes for the JSON members API (audit H6).
//
// The web team screens refuse to hand out the owner role, to touch the owner's
// membership, or to grant a role above the editor's own authority
// (ui/team_view.go resolveTeamRole). The JSON API wrote whatever it was sent,
// so a manager holding team.update could PUT {"role":"org_owner"} on themselves
// and then DELETE the real owner. These methods carry the same rules, and the
// API calls only these. The unguarded methods stay for system callers (admin
// tools, onboarding) that are not acting for a tenant member.

// AssignableRole resolves a role reference — a company role id, or a role key —
// to one of the organization's own roles that the actor may hand out.
//
// The owner role is never assignable here, by anyone, platform staff included:
// ownership moves only through a deliberate transfer, not a team edit. A
// non-owner may only grant a role whose every permission they hold themselves.
func (s *Service) AssignableRole(ctx context.Context, actor authctx.Actor, orgID int64, ref string) (*Role, error) {
	ref = strings.TrimSpace(ref)
	if orgID <= 0 || ref == "" {
		return nil, apperr.Validation("member.role_required", "A role is required.", nil)
	}
	if ref == "org_owner" || ref == "org_admin" {
		return nil, apperr.Forbidden("member.owner_role", "The owner role cannot be assigned here.")
	}
	roles, err := s.repo.ListRoles(ctx, orgID)
	if err != nil {
		return nil, err
	}
	id, _ := strconv.ParseInt(ref, 10, 64)
	var role *Role
	for _, r := range roles {
		if r == nil {
			continue
		}
		if (id > 0 && r.ID == id) || (id <= 0 && r.Key == ref) {
			role = r
			break
		}
	}
	if role == nil {
		return nil, apperr.Validation("member.role_invalid", "That role does not exist in this organization.", nil)
	}
	if role.IsOwner || role.Key == "org_owner" {
		return nil, apperr.Forbidden("member.owner_role", "The owner role cannot be assigned here.")
	}
	if !actor.IsOwner && !actor.IsStaff && !actor.CanAll(role.Permissions...) {
		return nil, apperr.Forbidden("member.role_above_caller", "You cannot grant a role with permissions you do not hold.")
	}
	return role, nil
}

// findMember returns a user's membership of one organization, or nil.
func (s *Service) findMember(ctx context.Context, orgID, userID int64) (*Member, error) {
	members, err := s.repo.ListMembersByOrg(ctx, orgID)
	if err != nil {
		return nil, err
	}
	for _, m := range members {
		if m != nil && m.UserID == userID {
			return m, nil
		}
	}
	return nil, nil
}

// memberIsOwner reports whether a membership is the company's owner: the
// legacy role key, or a company role flagged as the owner role.
func (s *Service) memberIsOwner(ctx context.Context, m *Member) (bool, error) {
	if m == nil {
		return false, nil
	}
	if m.RoleKey == "org_owner" {
		return true, nil
	}
	roleID := m.RoleID
	if m.OrgRoleID != nil && *m.OrgRoleID > 0 {
		roleID = *m.OrgRoleID
	}
	if roleID <= 0 {
		return false, nil
	}
	roles, err := s.repo.ListRoles(ctx, m.OrganizationID)
	if err != nil {
		return false, err
	}
	for _, r := range roles {
		if r != nil && r.ID == roleID {
			return r.IsOwner || r.Key == "org_owner", nil
		}
	}
	return false, nil
}

func errOwnerProtected() error {
	return apperr.Forbidden("member.owner_protected", "The organization owner cannot be changed or removed here.")
}

// AddMemberGuarded adds a user to the organization with a role the actor may
// grant. It refuses to touch the owner's membership (the insert is an upsert)
// and to take in an account that already belongs to another organization.
func (s *Service) AddMemberGuarded(ctx context.Context, actor authctx.Actor, orgID, userID int64, roleRef string) (*Member, error) {
	if orgID <= 0 || userID <= 0 {
		return nil, apperr.Validation("member.invalid", "Valid org and user IDs are required.", nil)
	}
	role, err := s.AssignableRole(ctx, actor, orgID, roleRef)
	if err != nil {
		return nil, err
	}
	existing, err := s.findMember(ctx, orgID, userID)
	if err != nil {
		return nil, err
	}
	if owner, err := s.memberIsOwner(ctx, existing); err != nil {
		return nil, err
	} else if owner {
		return nil, errOwnerProtected()
	}
	if existing == nil {
		elsewhere, err := s.UserBelongsElsewhere(ctx, userID, orgID)
		if err != nil {
			return nil, err
		}
		if elsewhere {
			return nil, apperr.Conflict("member.belongs_elsewhere", "This account belongs to another organization.")
		}
	}
	roleID := role.ID
	m := &Member{
		OrganizationID: orgID,
		UserID:         userID,
		RoleID:         role.ID,
		OrgRoleID:      &roleID,
		RoleKey:        role.Key,
		IsActive:       true,
	}
	if existing != nil {
		m.BranchID = existing.BranchID
		m.EmployeeCode = existing.EmployeeCode
		m.JobTitle = existing.JobTitle
	}
	if err := s.repo.AddMember(ctx, m); err != nil {
		return nil, err
	}
	s.log.InfoContext(ctx, "member added", "org_id", orgID, "user_id", userID, "role_id", role.ID, "by", actor.UserID)
	return m, nil
}

// UpdateMemberRoleGuarded moves a member to another of the organization's
// roles. The owner's membership is not editable here, and the role must be one
// the actor may grant. Both role columns are written so the resolver, which
// reads the company role, and older readers of role_key agree.
func (s *Service) UpdateMemberRoleGuarded(ctx context.Context, actor authctx.Actor, orgID, userID int64, roleRef string) error {
	if orgID <= 0 || userID <= 0 {
		return apperr.Validation("member.invalid", "Valid org and user IDs are required.", nil)
	}
	role, err := s.AssignableRole(ctx, actor, orgID, roleRef)
	if err != nil {
		return err
	}
	target, err := s.findMember(ctx, orgID, userID)
	if err != nil {
		return err
	}
	if target == nil {
		return apperr.NotFound("org_member")
	}
	if owner, err := s.memberIsOwner(ctx, target); err != nil {
		return err
	} else if owner {
		return errOwnerProtected()
	}
	key, roleID := role.Key, role.ID
	if err := s.repo.UpdateMember(ctx, orgID, target.ID, MemberPatch{RoleKey: &key, OrgRoleID: &roleID}); err != nil {
		return err
	}
	s.log.InfoContext(ctx, "member role changed", "org_id", orgID, "user_id", userID, "role_id", role.ID, "by", actor.UserID)
	return nil
}

// RemoveMemberGuarded removes a member who is not the owner.
func (s *Service) RemoveMemberGuarded(ctx context.Context, actor authctx.Actor, orgID, userID int64) error {
	if orgID <= 0 || userID <= 0 {
		return apperr.Validation("member.invalid", "Valid org and user IDs are required.", nil)
	}
	target, err := s.findMember(ctx, orgID, userID)
	if err != nil {
		return err
	}
	if target == nil {
		return apperr.NotFound("org_member")
	}
	if owner, err := s.memberIsOwner(ctx, target); err != nil {
		return err
	} else if owner {
		return errOwnerProtected()
	}
	if err := s.repo.RemoveMember(ctx, orgID, userID); err != nil {
		return err
	}
	s.log.InfoContext(ctx, "member removed", "org_id", orgID, "user_id", userID, "by", actor.UserID)
	return nil
}

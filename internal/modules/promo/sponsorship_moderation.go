package promo

import (
	"context"

	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
)

// Admin moderation of sponsorship requests: see them, approve them, reject
// them, or create one directly.
//
// Split from sponsorship_service.go, which was at the 400-line ceiling.
//
// The credit rule these share: a credit is taken once, when the vendor submits
// the request, and given back if the request is rejected or cancelled.
// Approving does not charge — see ActivateSponsorshipRequest.

// AdminListSponsorshipRequests returns all requests for admin moderation.
func (s *Service) AdminListSponsorshipRequests(ctx context.Context, limit, offset int) ([]*SponsorshipRequest, error) {
	return s.repo.ListAllSponsorshipRequests(database.AsSystem(ctx), limit, offset)
}

// AdminApproveSponsorshipRequest activates a pending request.
func (s *Service) AdminApproveSponsorshipRequest(ctx context.Context, id int64, notes string) (*SponsorshipRequest, error) {
	reviewerID, _ := authctx.UserID(ctx)
	sysCtx := database.AsSystem(ctx)

	sr, err := s.repo.GetSponsorshipRequestByID(sysCtx, id)
	if err != nil {
		return nil, err
	}
	if sr == nil {
		return nil, apperr.NotFound("sponsorship_request")
	}
	if sr.AdminStatus != AdminPending || sr.Status != SRSPending {
		return nil, apperr.Conflict("sponsorship.already_reviewed", i18n.TDefault("w4_mod.w4str_250_250"))
	}

	activated, err := s.repo.ActivateSponsorshipRequest(sysCtx, id, reviewerID)
	if err != nil {
		return nil, err
	}
	if notes != "" {
		_ = s.repo.UpdateSponsorshipRequestAdminStatus(sysCtx, id, AdminApproved, notes, reviewerID)
	}
	s.log.InfoContext(ctx, "sponsorship request approved", "request_id", id, "reviewer_id", reviewerID)
	return activated, nil
}

// AdminRejectSponsorshipRequest rejects a request and refunds the credit.
//
// The status change and the refund are one repository transaction guarded by
// the request's current state, so two staff rejecting at once, or a reject after
// the vendor cancelled, refund at most once (audit M2).
func (s *Service) AdminRejectSponsorshipRequest(ctx context.Context, id int64, notes string) error {
	reviewerID, _ := authctx.UserID(ctx)
	sysCtx := database.AsSystem(ctx)

	sr, err := s.repo.GetSponsorshipRequestByID(sysCtx, id)
	if err != nil {
		return err
	}
	if sr == nil {
		return apperr.NotFound("sponsorship_request")
	}
	if !rejectable(sr) {
		return apperr.Conflict("sponsorship.already_reviewed", i18n.TDefault("w4_mod.w4str_250_250"))
	}

	if err := s.repo.UpdateSponsorshipRequestAdminStatus(sysCtx, id, AdminRejected, notes, reviewerID); err != nil {
		return err
	}
	s.log.InfoContext(ctx, "sponsorship request rejected", "request_id", id, "reviewer_id", reviewerID)
	return nil
}

// rejectable mirrors the repository's reject guard: pending or approved, and
// not already withdrawn, rejected or expired.
func rejectable(sr *SponsorshipRequest) bool {
	if sr.AdminStatus != AdminPending && sr.AdminStatus != AdminApproved {
		return false
	}
	return sr.Status == SRSPending || sr.Status == SRSActive
}

// AdminCreateDirectSponsorship allows an admin to create and immediately activate a product or offer sponsorship.
func (s *Service) AdminCreateDirectSponsorship(ctx context.Context, sr *SponsorshipRequest) error {
	sysCtx := database.AsSystem(ctx)
	sr.AdminStatus = AdminApproved
	sr.Status = SRSActive
	if err := s.repo.CreateSponsorshipRequest(sysCtx, sr); err != nil {
		return err
	}
	reviewerID, _ := authctx.UserID(ctx)
	_, err := s.repo.ActivateSponsorshipRequest(sysCtx, sr.ID, reviewerID)
	return err
}

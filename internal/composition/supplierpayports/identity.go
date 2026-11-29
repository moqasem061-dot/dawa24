// Package supplierpayports adapts the identity, organization, notification and
// mail services to the ports of the supplierpay module, which imports none of
// them (AGENTS.md rule 5). It does field conversion and error translation only.
package supplierpayports

import (
	"context"
	"errors"

	"github.com/moqasem061-dot/dawa24/internal/modules/identity"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
)

// StepUp adapts identity.Service to supplierpay.StepUpVerifier.
type StepUp struct {
	Identity *identity.Service
}

var _ supplierpay.StepUpVerifier = StepUp{}

// MFAEnabled reports whether the user has a second factor on.
func (s StepUp) MFAEnabled(ctx context.Context, userID int64) (bool, error) {
	st, err := s.Identity.GetMFAStatus(ctx, userID)
	if err != nil {
		return false, err
	}
	return st != nil && st.Enabled, nil
}

// VerifyPassword checks the current password with the account lockout of Login.
func (s StepUp) VerifyPassword(ctx context.Context, userID int64, password string) error {
	err := s.Identity.VerifyPassword(ctx, userID, password)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, identity.ErrInvalidCredentials):
		return supplierpay.ErrWrongPassword
	case apperr.KindOf(err) == apperr.KindForbidden:
		return supplierpay.ErrAccountLocked
	}
	return err
}

// VerifyMFA checks a TOTP or recovery code.
func (s StepUp) VerifyMFA(ctx context.Context, userID int64, code string) (bool, error) {
	ok, err := s.Identity.VerifyMFA(ctx, userID, code)
	if err != nil && apperr.KindOf(err) == apperr.KindForbidden {
		return false, supplierpay.ErrAccountLocked
	}
	return ok, err
}

package identity

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
)

// VerifyMFA checks whether a code is a valid 6-digit TOTP code or an unused recovery code.
func (s *Service) VerifyMFA(ctx context.Context, userID int64, code string) (bool, error) {
	if userID <= 0 {
		return false, apperr.Validation("user_id.invalid", "Valid user ID is required.", nil)
	}

	mfa, err := s.repo.GetMFA(ctx, userID)
	if err != nil || mfa == nil || !mfa.Enabled || len(mfa.TOTPSecret) == 0 {
		return false, apperr.Validation("mfa.not_enabled", i18n.TDefault("w4_mod.w4str_187_187"), nil)
	}

	// A second factor guessed at 10 requests a minute per IP falls in hours to
	// an attacker spreading requests across addresses. The account's own
	// second-factor counter caps guesses per user. It is separate from the
	// password counter, which a correct password resets.
	now := time.Now().UTC()
	sec, _ := s.repo.GetSecurity(ctx, userID)
	if sec.IsLocked(now) || sec.MFAIsLocked(now) {
		return false, apperr.Forbidden("mfa.locked", "Too many failed verification attempts. Try again later.")
	}
	if !s.checkMFACode(ctx, mfa, code) {
		if _, _, err := s.repo.RecordMFAFailure(ctx, userID, now, MaxFailedLoginsBeforeLockout, DefaultLockoutDuration); err != nil {
			s.log.WarnContext(ctx, "record mfa failure", "user_id", userID, "error", err)
		}
		return false, nil
	}
	if err := s.repo.ClearMFAFailures(ctx, userID); err != nil {
		s.log.WarnContext(ctx, "clear mfa failures", "user_id", userID, "error", err)
	}
	return true, nil
}

// MFAIsLocked reports whether second-factor checks are refused right now.
func (s *UserSecurity) MFAIsLocked(now time.Time) bool {
	if s == nil || s.MFALockedUntil == nil {
		return false
	}
	return s.MFALockedUntil.After(now)
}

// checkMFACode reports whether code is a current TOTP code or an unused
// recovery code, consuming the recovery code when it matches.
func (s *Service) checkMFACode(ctx context.Context, mfa *UserMFA, code string) bool {
	userID := mfa.UserID
	cleanCode := strings.ToUpper(strings.TrimSpace(code))
	cleanCodeDigits := strings.ReplaceAll(cleanCode, "-", "")

	// 1. Try standard 6-digit TOTP code
	if len(cleanCodeDigits) == TOTPDigits {
		if step, ok := MatchTOTPStep(string(mfa.TOTPSecret), cleanCodeDigits, time.Now().UTC()); ok {
			return s.acceptTOTPStep(ctx, userID, step)
		}
	}

	// 2. Try single-use recovery code
	if len(mfa.RecoveryCodes) > 0 {
		var existingCodes []string
		if err := json.Unmarshal(mfa.RecoveryCodes, &existingCodes); err == nil && len(existingCodes) > 0 {
			for i, rCode := range existingCodes {
				if recoveryCodeMatches(rCode, cleanCode) {
					return s.consumeRecoveryCode(ctx, mfa, existingCodes, i)
				}
			}
		}
	}

	return false
}

// MFAFactorStore is the atomic second-factor bookkeeping a repository may
// offer. The Postgres repository does; a code is then single use even when two
// requests present it at the same moment (audit L4).
type MFAFactorStore interface {
	// AdvanceTOTPStep records step as the newest accepted TOTP time step and
	// reports false when a code from this step or a later one was already used.
	AdvanceTOTPStep(ctx context.Context, userID, step int64) (bool, error)
	// ConsumeRecoveryCodes swaps the stored recovery codes from old to updated
	// only if they still equal old, and reports whether it did.
	ConsumeRecoveryCodes(ctx context.Context, userID int64, old, updated []byte) (bool, error)
}

// acceptTOTPStep refuses a TOTP code from a time step that was already used.
// Without it a code observed over a shoulder or in a proxy log could be
// replayed for up to 90 seconds.
func (s *Service) acceptTOTPStep(ctx context.Context, userID, step int64) bool {
	store, ok := s.repo.(MFAFactorStore)
	if !ok {
		return true
	}
	fresh, err := store.AdvanceTOTPStep(ctx, userID, step)
	if err != nil {
		s.log.WarnContext(ctx, "record totp step", "user_id", userID, "error", err)
		return false
	}
	if !fresh {
		s.log.WarnContext(ctx, "totp code replayed", "user_id", userID)
	}
	return fresh
}

// consumeRecoveryCode removes one recovery code. The removal is a compare and
// swap on the stored list, so two requests presenting the same code cannot both
// succeed; the loser is refused.
func (s *Service) consumeRecoveryCode(ctx context.Context, mfa *UserMFA, codes []string, i int) bool {
	updated := make([]string, 0, len(codes)-1)
	updated = append(updated, codes[:i]...)
	updated = append(updated, codes[i+1:]...)
	updatedBytes, err := json.Marshal(updated)
	if err != nil {
		return false
	}
	if store, ok := s.repo.(MFAFactorStore); ok {
		swapped, err := store.ConsumeRecoveryCodes(ctx, mfa.UserID, mfa.RecoveryCodes, updatedBytes)
		if err != nil {
			s.log.WarnContext(ctx, "consume recovery code", "user_id", mfa.UserID, "error", err)
			return false
		}
		if !swapped {
			return false
		}
	} else {
		mfa.RecoveryCodes = updatedBytes
		_ = s.repo.UpsertMFA(ctx, mfa)
	}
	mfa.RecoveryCodes = updatedBytes
	s.log.WarnContext(ctx, "recovery code consumed for login", "user_id", mfa.UserID, "remaining_codes", len(updated))
	return true
}

// Recovery codes are stored as SHA-256 digests (prefix "h1:"), so a database
// read no longer yields working second factors. Codes stored before this
// change are plain text and still accepted until used or regenerated.
const recoveryHashPrefix = "h1:"

func normalizeRecoveryCode(c string) string {
	return strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(c)), "-", "")
}

func hashRecoveryCode(c string) string {
	sum := sha256.Sum256([]byte(normalizeRecoveryCode(c)))
	return recoveryHashPrefix + hex.EncodeToString(sum[:])
}

func hashRecoveryCodes(codes []string) []string {
	out := make([]string, len(codes))
	for i, c := range codes {
		out[i] = hashRecoveryCode(c)
	}
	return out
}

// recoveryCodeMatches compares a submitted code with one stored entry, hashed
// or legacy plain text, in constant time.
func recoveryCodeMatches(stored, submitted string) bool {
	if strings.HasPrefix(stored, recoveryHashPrefix) {
		return subtle.ConstantTimeCompare([]byte(stored), []byte(hashRecoveryCode(submitted))) == 1
	}
	return subtle.ConstantTimeCompare([]byte(normalizeRecoveryCode(stored)), []byte(normalizeRecoveryCode(submitted))) == 1
}

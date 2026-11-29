package supplierpay

import (
	"strings"

	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
)

// Every error here has a stable code "supplierpay.<name>". Its bilingual text is
// the i18n key "supplierpay.err.<name>" (see ErrorKey), so the UI shows Arabic
// or English from one place. Msg is English and user-safe: it never carries
// Stryve's text, a credential or a mobile number.
var (
	ErrNoConnection = apperr.NotFound("supplierpay.connection")

	ErrStepUpPassword = apperr.Validation("supplierpay.step_up_password",
		"The password is not correct.", map[string]string{"current_password": "invalid"})
	ErrStepUpCode = apperr.Validation("supplierpay.step_up_code",
		"The verification code is missing or not correct.", map[string]string{"totp_code": "invalid"})
	ErrStepUpLocked = apperr.New(apperr.KindRateLimited, "supplierpay.step_up_locked",
		"Too many failed confirmations. Try again in 15 minutes.")
	ErrAttemptsLimited = apperr.New(apperr.KindRateLimited, "supplierpay.attempts_limited",
		"Too many connection attempts. Try again in a few minutes.")

	ErrFieldRequired = apperr.Validation("supplierpay.field_required",
		"Client ID, Client Secret and Secret Key are all required.", nil)
	ErrFieldTooLong = apperr.Validation("supplierpay.field_too_long",
		"A credential is longer than 256 characters.", nil)

	// Probe outcomes (research R3). Nothing is saved on any of them.
	ErrProbeSignatureRejected = apperr.Validation("supplierpay.signature_rejected",
		"Stryve rejected the signature. Check the Secret Key.", nil)
	ErrProbeCredentialsRejected = apperr.Validation("supplierpay.credentials_rejected",
		"Stryve rejected the client ID or client secret.", nil)
	ErrProbeUnexpected = apperr.Validation("supplierpay.unexpected_response",
		"Stryve answered in a way we cannot trust. Nothing was saved.", nil)
	ErrProbeUnavailable = apperr.New(apperr.KindUnavailable, "supplierpay.probe_unavailable",
		"Stryve could not be reached to verify the account. Try again later.")

	ErrAlreadyConnected = apperr.Conflict("supplierpay.already_connected",
		"Stryve is already connected. Use replace to change the account.")
	ErrNotConnected = apperr.Conflict("supplierpay.not_connected",
		"Stryve is not connected.")
	ErrPendingExists = apperr.Conflict("supplierpay.pending_exists",
		"A replacement is already waiting. Cancel it first.")
	ErrNoPending = apperr.Conflict("supplierpay.no_pending",
		"There is no replacement waiting.")
	ErrSuspended = apperr.Forbidden("supplierpay.suspended",
		"This connection is suspended by the platform.")
	ErrOpenInvoices = apperr.Conflict("supplierpay.open_invoices",
		"Unpaid Stryve invoices are still open.")
	ErrConnectionChanged = apperr.Conflict("supplierpay.connection_changed",
		"The connection changed while you were editing. Reload and try again.")
	ErrNotDisconnectedStatus = apperr.Validation("supplierpay.bad_status",
		"The status must be active or off.", nil)
)

// ErrorKey is the i18n key holding the bilingual text of one of this module's
// errors, or "" for any other error.
func ErrorKey(err error) string {
	e, ok := apperr.As(err)
	if !ok || !strings.HasPrefix(e.Code, "supplierpay.") {
		return ""
	}
	return "supplierpay.err." + strings.TrimPrefix(e.Code, "supplierpay.")
}

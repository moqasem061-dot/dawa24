package ui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/modules/identity"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/mailer"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
)

type sendEmailOTPReq struct {
	Email string `json:"email"`
}

type sendEmailOTPResp struct {
	OK        bool   `json:"ok"`
	Email     string `json:"email,omitempty"`
	ExpiresIn int    `json:"expires_in,omitempty"`
	Cooldown  int    `json:"cooldown,omitempty"`
	MockCode  string `json:"mock_code,omitempty"`
	Error     string `json:"error,omitempty"`
	Message   string `json:"message,omitempty"`
}

// SendEmailOTP handles POST /auth/email/send-otp for registration verification.
func (h *UIHandler) SendEmailOTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lang := langOf(r)

	rawEmail := strings.TrimSpace(r.PostFormValue("email"))
	if rawEmail == "" && strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		var req sendEmailOTPReq
		if err := json.NewDecoder(r.Body).Decode(&req); err == nil { // nolint:errswallow: a body that is not JSON falls through to the validation below
			rawEmail = strings.TrimSpace(req.Email)
		}
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	cleanEmail := identity.NormalizeEmail(rawEmail)
	if cleanEmail == "" || !strings.Contains(cleanEmail, "@") || !strings.Contains(cleanEmail, ".") {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(sendEmailOTPResp{
			OK:      false,
			Error:   "invalid_email",
			Message: i18n.T(lang, "auth.email.invalid_email"),
		})
		return
	}

	if h.idSvc == nil {
		writeSendEmailOTPUnavailable(w, lang)
		return
	}
	registered, err := h.emailAlreadyRegistered(ctx, cleanEmail)
	if err != nil {
		h.log.ErrorContext(ctx, "failed to check registration email", "error", err)
		writeSendEmailOTPUnavailable(w, lang)
		return
	}
	if registered {
		// Answer exactly as for a new address, so this endpoint does not tell a
		// stranger which emails have an account (audit L3). The owner of the
		// address is told by email instead. The notice is rate-limited through
		// the same OTP engine, so the endpoint cannot be used to mail-bomb them.
		if _, _, err := h.EmailOTP().GenerateOTP(cleanEmail, "registration-existing", 15*time.Minute); err == nil {
			h.safeGo("notify-existing-account-registration", func() {
				if sendErr := h.Mailer().SendNotification(context.Background(), cleanEmail,
					i18n.T(lang, "auth.email.existing_account_title"), i18n.T(lang, "auth.email.existing_account_body"),
					h.baseURL+"/auth/login", lang); sendErr != nil {
					h.log.WarnContext(ctx, "failed to send existing-account notice", "error", sendErr)
				}
			})
		}
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(sendEmailOTPResp{
			OK:        true,
			Email:     cleanEmail,
			ExpiresIn: 900,
			Cooldown:  60,
			Message:   i18n.T(lang, "auth.email.code_sent"),
		})
		return
	}

	engine := h.EmailOTP()
	code, cooldown, err := engine.GenerateOTP(cleanEmail, "registration", 15*time.Minute)
	if err != nil {
		if errors.Is(err, mailer.ErrOTPInCooldown) {
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(sendEmailOTPResp{
				OK:       false,
				Error:    "cooldown",
				Cooldown: cooldown,
				Message:  i18n.T(lang, "auth.email.cooldown"),
			})
			return
		}
		if errors.Is(err, mailer.ErrOTPHourlyExceeded) {
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(sendEmailOTPResp{
				OK:      false,
				Error:   "rate_limited",
				Message: i18n.T(lang, "auth.email.rate_limit"),
			})
			return
		}
		h.log.ErrorContext(ctx, "failed to generate email otp", "email", cleanEmail, "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(sendEmailOTPResp{
			OK:      false,
			Error:   "generation_failed",
			Message: i18n.T(lang, "auth.email.error_sending"),
		})
		return
	}

	// Deliver 6-digit OTP via mailer
	err = h.Mailer().SendOTP(ctx, cleanEmail, code, "registration", lang)
	if err != nil {
		h.log.WarnContext(ctx, "failed to send registration email otp", "email", cleanEmail, "error", err)
		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(sendEmailOTPResp{
			OK:      false,
			Error:   "send_failed",
			Message: i18n.T(lang, "auth.email.error_sending"),
		})
		return
	}

	resp := sendEmailOTPResp{
		OK:        true,
		Email:     cleanEmail,
		ExpiresIn: 900,
		Cooldown:  60,
		Message:   i18n.T(lang, "auth.email.code_sent"),
	}

	// In test/mock mode without configured SMTP, surface the code only for non-production development
	if h.Mailer().IsMock() && !isProductionEnv() && devShowMockOTP() {
		resp.MockCode = code
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(resp)
}

type verifyEmailOTPReq struct {
	Email string `json:"email"`
	Code  string `json:"code"`
}

type verifyEmailOTPResp struct {
	OK       bool   `json:"ok"`
	Verified bool   `json:"verified"`
	Email    string `json:"email,omitempty"`
	Token    string `json:"token,omitempty"`
	Error    string `json:"error,omitempty"`
	Message  string `json:"message,omitempty"`
}

// VerifyEmailOTP handles POST /auth/email/verify-otp for registration verification.
func (h *UIHandler) VerifyEmailOTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lang := langOf(r)

	rawEmail := strings.TrimSpace(r.PostFormValue("email"))
	code := strings.TrimSpace(r.PostFormValue("code"))

	if rawEmail == "" && strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		var req verifyEmailOTPReq
		if err := json.NewDecoder(r.Body).Decode(&req); err == nil { // nolint:errswallow: a body that is not JSON falls through to the validation below
			rawEmail = strings.TrimSpace(req.Email)
			code = strings.TrimSpace(req.Code)
		}
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	cleanEmail := identity.NormalizeEmail(rawEmail)
	if cleanEmail == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(verifyEmailOTPResp{
			OK:      false,
			Error:   "invalid_email",
			Message: i18n.T(lang, "auth.email.invalid_email"),
		})
		return
	}

	if code == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(verifyEmailOTPResp{
			OK:      false,
			Error:   "missing_code",
			Message: i18n.T(lang, "auth.email.invalid_code"),
		})
		return
	}

	engine := h.EmailOTP()
	valid, err := engine.VerifyOTP(cleanEmail, "registration", code)
	if !valid || err != nil {
		w.WriteHeader(http.StatusBadRequest)
		errKey := "auth.email.invalid_code"
		errCode := "invalid_code"
		if errors.Is(err, mailer.ErrOTPMaxAttempts) {
			w.WriteHeader(http.StatusTooManyRequests)
			errKey = "auth.email.max_attempts"
			errCode = "max_attempts_exceeded"
		} else if errors.Is(err, mailer.ErrOTPExpired) {
			errKey = "auth.email.expired_code"
			errCode = "expired_code"
		}
		_ = json.NewEncoder(w).Encode(verifyEmailOTPResp{
			OK:      false,
			Error:   errCode,
			Message: i18n.Translate(lang, errKey),
		})
		return
	}

	token, err := mailer.SignEmailToken(cleanEmail, h.phoneSecret(), 30*time.Minute)
	if err != nil {
		h.log.ErrorContext(ctx, "failed to sign verified email token", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(verifyEmailOTPResp{
			OK:      false,
			Error:   "token_sign_failed",
			Message: i18n.T(lang, "auth.email.invalid_code"),
		})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(verifyEmailOTPResp{
		OK:       true,
		Verified: true,
		Email:    cleanEmail,
		Token:    token,
		Message:  i18n.T(lang, "auth.email.verified"),
	})
}

func isProductionEnv() bool {
	env := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	return env == "prod" || env == "production"
}

func devShowMockOTP() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("DEV_SHOW_MOCK_OTP")))
	return v == "true" || v == "1" || v == "yes"
}

func (h *UIHandler) emailAlreadyRegistered(ctx context.Context, email string) (bool, error) {
	user, err := h.idSvc.GetUserByEmail(database.AsSystem(ctx), email)
	if err == nil { // nolint:errswallow: not-found and dependency errors are handled below
		return user != nil, nil
	}
	if apperr.KindOf(err) == apperr.KindNotFound {
		return false, nil
	}
	return false, err
}

func writeSendEmailOTPUnavailable(w http.ResponseWriter, lang string) {
	w.WriteHeader(http.StatusServiceUnavailable)
	_ = json.NewEncoder(w).Encode(sendEmailOTPResp{
		OK: false, Error: "service_unavailable", Message: i18n.T(lang, "common.service_unavailable"),
	})
}

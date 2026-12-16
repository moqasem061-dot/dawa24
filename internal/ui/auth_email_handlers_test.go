package ui

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/modules/identity"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
)

type emailLookupRepository struct {
	identity.Repository
	user *identity.User
	err  error
}

func (r *emailLookupRepository) GetUserByEmail(context.Context, string) (*identity.User, error) {
	return r.user, r.err
}

// Audit L3: the endpoint answers a registered address exactly as it answers a
// new one, so it cannot be used to find out who has an account.
func TestSendEmailOTPDoesNotRevealARegisteredAddress(t *testing.T) {
	registered := sendEmailOTPRequest(emailOTPTestHandler(&emailLookupRepository{user: &identity.User{Email: "registered@example.com"}}))
	fresh := sendEmailOTPRequest(emailOTPTestHandler(&emailLookupRepository{err: apperr.NotFound("user")}))

	if registered.Code != fresh.Code || registered.Code != http.StatusOK {
		t.Fatalf("status registered=%d new=%d, want both 200", registered.Code, fresh.Code)
	}
	if registered.Body.String() != fresh.Body.String() {
		t.Fatalf("responses differ:\nregistered: %s\nnew:        %s", registered.Body.String(), fresh.Body.String())
	}
	if strings.Contains(registered.Body.String(), "already_registered") || strings.Contains(registered.Body.String(), "مسجل بالفعل") {
		t.Fatalf("response still says the address is registered: %s", registered.Body.String())
	}
}

func TestSendEmailOTPStopsWhenRegistrationLookupFails(t *testing.T) {
	handler := emailOTPTestHandler(&emailLookupRepository{err: errors.New("database unavailable")})
	response := sendEmailOTPRequest(handler)

	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d; body: %s", response.Code, http.StatusServiceUnavailable, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"service_unavailable"`) {
		t.Fatalf("response = %s, want service_unavailable error", response.Body.String())
	}
}

func emailOTPTestHandler(repo *emailLookupRepository) *UIHandler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return &UIHandler{idSvc: identity.NewService(repo, nil, logger), log: logger}
}

func sendEmailOTPRequest(handler *UIHandler) *httptest.ResponseRecorder {
	form := url.Values{"email": {"registered@example.com"}}
	request := httptest.NewRequestWithContext(
		context.Background(), http.MethodPost, "/auth/email/send-otp", strings.NewReader(form.Encode()),
	)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()
	handler.SendEmailOTP(response, request)
	return response
}

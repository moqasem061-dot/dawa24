package ui

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/features"
	"github.com/moqasem061-dot/dawa24/internal/platform/httpx"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryvegate"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
)

const stryveCanary = "canary-secret-value-Q7x2"

// stubPay is a supplierPayService that records calls.
type stubPay struct {
	calls    []string
	conn     *supplierpay.Connection
	submit   error
	needCode bool
}

func (s *stubPay) Status(context.Context, int64) (*supplierpay.Connection, error) { return s.conn, nil }
func (s *stubPay) RequiresCode(context.Context, int64) bool                       { return s.needCode }
func (s *stubPay) Submit(_ context.Context, _ supplierpay.Actor, in supplierpay.SubmitInput) (supplierpay.SubmitResult, error) {
	s.calls = append(s.calls, "submit")
	if s.submit != nil {
		return supplierpay.SubmitResult{}, s.submit
	}
	return supplierpay.SubmitResult{Kind: supplierpay.SubmitConnected}, nil
}
func (s *stubPay) CancelPending(context.Context, supplierpay.Actor) error {
	s.calls = append(s.calls, "cancel")
	return nil
}
func (s *stubPay) Toggle(context.Context, supplierpay.Actor) (supplierpay.ConnectionStatus, error) {
	s.calls = append(s.calls, "toggle")
	return supplierpay.ConnOff, nil
}
func (s *stubPay) Disconnect(context.Context, supplierpay.Actor, supplierpay.DisconnectInput) (supplierpay.DisconnectResult, error) {
	s.calls = append(s.calls, "disconnect")
	return supplierpay.DisconnectResult{}, nil
}

func stryveHandler(t *testing.T, on bool) (*UIHandler, *stubPay) {
	t.Helper()
	stryvegate.SetDeployment(on)
	restore := features.SetGlobal(features.NewStatic(map[string]bool{features.KeyStryveEnabled: on}))
	t.Cleanup(func() { restore(); stryvegate.SetDeployment(false) })
	h := NewUIHandler(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	stub := &stubPay{}
	h.supplierPay = stub
	return h, stub
}

func stryveActor(perms ...string) authctx.Actor {
	return authctx.Actor{UserID: 5, OrganizationID: 7, OrgID: 7, OrgType: "vendor", OrgStatus: "approved", Permissions: perms}
}

// stryveRouter mounts the real routes behind a middleware that signs the actor in.
func stryveRouter(h *UIHandler, actor *authctx.Actor, csrf bool) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if actor != nil {
				req = req.WithContext(authctx.WithActor(req.Context(), *actor))
			}
			next.ServeHTTP(w, req)
		})
	})
	if csrf {
		r.Use(httpx.CSRF(true))
	}
	h.registerVendorStryveRoutes(r)
	return r
}

func stryvePost(path string, v url.Values) *http.Request {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func connectValues() url.Values {
	return url.Values{
		"client_id": {stryveCanary + "-id"}, "client_secret": {stryveCanary}, "signing_key": {stryveCanary + "-key"},
		"current_password": {stryveCanary + "-pw"}, "totp_code": {"123456"},
	}
}

var stryvePaths = []struct{ method, path string }{
	{http.MethodGet, "/vendor/settings/payments/stryve"},
	{http.MethodPost, "/vendor/settings/payments/stryve"},
	{http.MethodPost, "/vendor/settings/payments/stryve/pending/cancel"},
	{http.MethodPost, "/vendor/settings/payments/stryve/toggle"},
	{http.MethodPost, "/vendor/settings/payments/stryve/disconnect"},
}

func TestStryveRoutesDoNotExistWithoutTheService(t *testing.T) {
	h, _ := stryveHandler(t, true)
	h.supplierPay = nil
	actor := stryveActor("vendor.payment_integration.manage")
	for _, p := range stryvePaths {
		w := httptest.NewRecorder()
		stryveRouter(h, &actor, false).ServeHTTP(w, stryvePost(p.path, connectValues()))
		if w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s = %d with the feature off on this deployment", p.method, p.path, w.Code)
		}
	}
}

func TestStryveRoutesNeedThePermission(t *testing.T) {
	h, stub := stryveHandler(t, true)
	cases := map[string]*authctx.Actor{
		"anonymous":       nil,
		"no permission":   ptr(stryveActor("vendor.order.view")),
		"wrong grant":     ptr(stryveActor("vendor.integration.manage")),
		"no organization": ptr(authctx.Actor{UserID: 5, Permissions: []string{"vendor.payment_integration.manage"}}),
	}
	for name, actor := range cases {
		for _, p := range stryvePaths {
			w := httptest.NewRecorder()
			var req *http.Request
			if p.method == http.MethodGet {
				req = httptest.NewRequest(http.MethodGet, p.path, nil)
			} else {
				req = stryvePost(p.path, connectValues())
			}
			stryveRouter(h, actor, false).ServeHTTP(w, req)
			if w.Code == http.StatusOK || strings.Contains(w.Body.String(), "stryve-client-id") {
				t.Errorf("%s: %s %s was served (%d)", name, p.method, p.path, w.Code)
			}
		}
	}
	if len(stub.calls) != 0 {
		t.Errorf("the service was called without the permission: %v", stub.calls)
	}
	// The holder is served.
	owner := stryveActor("vendor.payment_integration.manage")
	w := httptest.NewRecorder()
	stryveRouter(h, &owner, false).ServeHTTP(w, httptest.NewRequest(http.MethodGet, stryvePaths[0].path, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("holder GET = %d", w.Code)
	}
}

func ptr[T any](v T) *T { return &v }

func TestStryvePostsNeedACSRFToken(t *testing.T) {
	h, stub := stryveHandler(t, true)
	actor := stryveActor("vendor.payment_integration.manage")
	router := stryveRouter(h, &actor, true)
	for _, p := range stryvePaths[1:] {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, stryvePost(p.path, connectValues()))
		if w.Code != http.StatusForbidden {
			t.Errorf("POST %s without a CSRF token = %d, want 403", p.path, w.Code)
		}
		// A token that does not match the cookie is refused too.
		req := stryvePost(p.path, connectValues())
		req.AddCookie(&http.Cookie{Name: httpx.CSRFCookieName, Value: "cookie-token"})
		req.Header.Set(httpx.CSRFHeaderName, "another-token")
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("POST %s with a wrong CSRF token = %d, want 403", p.path, w.Code)
		}
	}
	if len(stub.calls) != 0 {
		t.Fatalf("the service ran without a valid CSRF token: %v", stub.calls)
	}
	// With a matching token the form goes through.
	req := stryvePost(stryvePaths[1].path, connectValues())
	req.AddCookie(&http.Cookie{Name: httpx.CSRFCookieName, Value: "same-token"})
	req.Header.Set(httpx.CSRFHeaderName, "same-token")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusSeeOther || len(stub.calls) != 1 {
		t.Fatalf("valid POST = %d, calls %v", w.Code, stub.calls)
	}
}

var secretInput = regexp.MustCompile(`<input[^>]*name="(client_id|client_secret|signing_key|current_password|totp_code)"[^>]*>`)

func TestStryveFormsAreWriteOnly(t *testing.T) {
	h, stub := stryveHandler(t, true)
	now := time.Now()
	stub.needCode = true
	stub.conn = &supplierpay.Connection{
		Status: supplierpay.ConnActive, ClientIDHint: "9f3a", ConnectedAt: now, CredentialsVersion: 1,
		PendingVersion: ptr(2), PendingEffectiveAt: ptr(now.Add(24 * time.Hour)), PendingHint: "0001",
	}
	actor := stryveActor("vendor.payment_integration.manage")
	router := stryveRouter(h, &actor, false)

	// A submission redirects; nothing the user typed travels in the redirect.
	w := httptest.NewRecorder()
	router.ServeHTTP(w, stryvePost(stryvePaths[1].path, connectValues()))
	if w.Code != http.StatusSeeOther {
		t.Fatalf("submit = %d", w.Code)
	}
	if loc := w.Header().Get("Location"); strings.Contains(loc, stryveCanary) {
		t.Fatalf("the redirect echoes a typed value: %s", loc)
	}

	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, stryvePaths[0].path, nil))
	body := w.Body.String()
	if strings.Contains(body, stryveCanary) {
		t.Fatal("the page contains a submitted value")
	}
	inputs := secretInput.FindAllString(body, -1)
	if len(inputs) < 5 {
		t.Fatalf("expected the credential, password and code inputs, found %d", len(inputs))
	}
	for _, in := range inputs {
		if strings.Contains(in, "value=") {
			t.Errorf("an input is pre-filled: %s", in)
		}
		if strings.Contains(in, `name="client_secret"`) || strings.Contains(in, `name="signing_key"`) {
			if !strings.Contains(in, `type="password"`) {
				t.Errorf("a secret is not a password field: %s", in)
			}
		}
		if !strings.Contains(in, "autocomplete=") {
			t.Errorf("an input lacks autocomplete: %s", in)
		}
	}
	for _, want := range []string{`autocomplete="off"`, "••••9f3a", "0001", `action="/vendor/settings/payments/stryve/pending/cancel"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	// The Secret Key label follows Stryve's own name for the third credential.
	if !strings.Contains(body, "Secret Key") && !strings.Contains(body, "المفتاح السري") {
		t.Error("the third credential is not labelled Secret Key")
	}

	// A user without two-step sign-in is not asked for a code.
	stub.needCode = false
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, stryvePaths[0].path, nil))
	if strings.Contains(w.Body.String(), `name="totp_code"`) {
		t.Error("a code is requested from a user without two-step sign-in")
	}
}

func TestStryveFlashMessagesAreBilingual(t *testing.T) {
	h, stub := stryveHandler(t, true)
	actor := stryveActor("vendor.payment_integration.manage")
	router := stryveRouter(h, &actor, false)
	tr := i18n.T

	noticeFor := func(path string) string {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, stryvePost(path, connectValues()))
		u, err := url.Parse(w.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if q.Get("notice_type") != "error" && q.Get("notice") != "error" {
			t.Fatalf("expected an error notice, got %v", u.RawQuery)
		}
		if m := q.Get("notice_msg"); m != "" {
			return m
		}
		return q.Get("msg")
	}
	stub.submit = supplierpay.ErrStepUpPassword
	ar := noticeFor(stryvePaths[1].path + "?lang=ar")
	en := noticeFor(stryvePaths[1].path + "?lang=en")
	if ar != tr("ar", "supplierpay.err.step_up_password") || en != tr("en", "supplierpay.err.step_up_password") || ar == en {
		t.Errorf("notices ar=%q en=%q", ar, en)
	}

	// An error that is not ours never reaches the page.
	stub.submit = errors.New("pq: connection refused to 10.0.0.5 password=hunter2")
	generic := noticeFor(stryvePaths[1].path + "?lang=en")
	if generic != tr("en", "supplierpay.err.generic") || strings.Contains(generic, "hunter2") {
		t.Errorf("unexpected error text leaked: %q", generic)
	}

	// Every error key the module can produce has both languages.
	for _, e := range []error{
		supplierpay.ErrStepUpPassword, supplierpay.ErrStepUpCode, supplierpay.ErrStepUpLocked, supplierpay.ErrAttemptsLimited,
		supplierpay.ErrFieldRequired, supplierpay.ErrFieldTooLong, supplierpay.ErrProbeSignatureRejected,
		supplierpay.ErrProbeCredentialsRejected, supplierpay.ErrProbeUnexpected, supplierpay.ErrProbeUnavailable,
		supplierpay.ErrAlreadyConnected, supplierpay.ErrNotConnected, supplierpay.ErrPendingExists, supplierpay.ErrNoPending,
		supplierpay.ErrSuspended, supplierpay.ErrOpenInvoices, supplierpay.ErrConnectionChanged, supplierpay.ErrNoConnection,
	} {
		key := supplierpay.ErrorKey(e)
		a, b := tr("ar", key), tr("en", key)
		if key == "" || a == "" || b == "" || a == key || b == key || a == b {
			t.Errorf("error %v: key %q ar=%q en=%q", e, key, a, b)
		}
	}
}

func TestStryveRefusesChangesWhileTheSwitchIsOff(t *testing.T) {
	h, stub := stryveHandler(t, false)
	actor := stryveActor("vendor.payment_integration.manage")
	router := stryveRouter(h, &actor, false)
	for _, p := range []string{stryvePaths[1].path, stryvePaths[3].path, stryvePaths[4].path} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, stryvePost(p+"?lang=en", connectValues()))
		if w.Code != http.StatusSeeOther {
			t.Fatalf("POST %s = %d", p, w.Code)
		}
	}
	for _, c := range stub.calls {
		if c != "cancel" {
			t.Fatalf("a change ran while the platform switch is off: %v", stub.calls)
		}
	}
	// The page explains and offers no form.
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, stryvePaths[0].path+"?lang=en", nil))
	body := w.Body.String()
	if !strings.Contains(body, i18n.T("en", "supplierpay.ui.not_available")) || strings.Contains(body, `name="client_secret"`) {
		t.Error("the page must say Stryve is unavailable and hide the form")
	}
}

func TestStryveSuspensionReasonIsShownToTheSupplier(t *testing.T) {
	h, stub := stryveHandler(t, true)
	now := time.Now()
	stub.conn = &supplierpay.Connection{
		Status: supplierpay.ConnActive, ConnectedAt: now, AdminSuspendedAt: &now,
		SuspensionReason: map[string]string{"ar": "سبب الإيقاف", "en": "Fraud review"},
	}
	actor := stryveActor("vendor.payment_integration.manage")
	w := httptest.NewRecorder()
	stryveRouter(h, &actor, false).ServeHTTP(w, httptest.NewRequest(http.MethodGet, stryvePaths[0].path+"?lang=en", nil))
	body := w.Body.String()
	for _, want := range []string{"Fraud review", i18n.T("en", "supplierpay.ui.suspended_title"), i18n.T("en", "supplierpay.ui.status.suspended")} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
}

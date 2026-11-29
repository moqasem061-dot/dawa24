package stryve_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve/fake"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// Canary values. They must never appear in a log line, an error or a page.
const (
	canaryID     = "canary-client-id-9f3a"
	canarySecret = "canary-client-secret-77c1"
	canaryKey    = "canary-signing-key-b5d2"
	canaryMobile = "01012345678"
)

type env struct {
	srv  *fake.Server
	cli  stryve.Client
	cred stryve.Credentials
	logs *bytes.Buffer
}

func newEnv(t *testing.T, mutate func(*stryve.Config)) *env {
	t.Helper()
	srv := fake.New(fake.Account{ClientID: canaryID, ClientSecret: canarySecret, SigningKey: canaryKey})
	t.Cleanup(srv.Close)
	logs := &bytes.Buffer{}
	cfg := stryve.Config{
		BaseURL: srv.URL,
		Now:     func() time.Time { return time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC) },
		Log:     slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
	if mutate != nil {
		mutate(&cfg)
	}
	cli, err := stryve.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return &env{srv: srv, cli: cli, logs: logs, cred: stryve.Credentials{
		ConnectionID: 11, ClientID: canaryID, ClientSecret: canarySecret, SigningKey: canaryKey,
	}}
}

// withToken fetches a real token so later calls do not refresh it. It uses a
// private client so the limiter under test is not charged for the call.
func (e *env) withToken(t *testing.T) {
	t.Helper()
	plain, err := stryve.New(stryve.Config{BaseURL: e.srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := plain.Token(context.Background(), e.cred)
	if err != nil {
		t.Fatal(err)
	}
	e.cred.AccessToken = tok.AccessToken
}

func (e *env) create(t *testing.T, ref string, amount string) stryve.CreateInvoiceResult {
	t.Helper()
	res, err := e.cli.CreateInvoice(context.Background(), e.cred, stryve.CreateInvoiceRequest{
		SupplierReference: ref, Amount: money.MustParse(amount), Description: "Order",
		ReturnURL: "https://dawa24.example/payments/stryve/return/tok",
	})
	if err != nil {
		t.Fatalf("CreateInvoice: %v", err)
	}
	return res
}

func wantCode(t *testing.T, err error, want stryve.Code) {
	t.Helper()
	if got := stryve.CodeOf(err); got != want {
		t.Fatalf("code = %q (err %v), want %q", got, err, want)
	}
}

func TestTokenIssuedAndRejected(t *testing.T) {
	e := newEnv(t, nil)
	tok, err := e.cli.Token(context.Background(), e.cred)
	if err != nil || tok.AccessToken == "" {
		t.Fatalf("Token = %+v, %v", tok, err)
	}
	if want := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC).Add(365 * 24 * time.Hour); !tok.ExpiresAt.Equal(want) {
		t.Errorf("ExpiresAt = %v, want %v", tok.ExpiresAt, want)
	}
	reqs := e.srv.RequestsTo("/oauth2/token")
	if len(reqs) != 1 || !strings.HasPrefix(reqs[0].ContentType, "multipart/form-data") {
		t.Fatalf("token request not multipart: %+v", reqs)
	}
	if reqs[0].Fields["grantType"] != "client_credentials" {
		t.Errorf("grantType = %q", reqs[0].Fields["grantType"])
	}

	bad := e.cred
	bad.ClientSecret = "wrong"
	_, err = e.cli.Token(context.Background(), bad)
	wantCode(t, err, stryve.CodeCredentialsRejected)
}

func TestCreateInvoiceMoneyIsExactAndSigned(t *testing.T) {
	e := newEnv(t, nil)
	for i, amount := range []string{"0.10", "1234.55", "99999.99", "5.00"} {
		ref := fmt.Sprintf("D24-SH-%d-ABCDEFGH", i)
		res := e.create(t, ref, amount)
		if res.InvoiceID == "" || !strings.HasPrefix(res.RedirectURL, "https://") {
			t.Fatalf("result = %+v", res)
		}
		inv, ok := e.srv.Invoice(res.InvoiceID)
		if !ok || inv.Amount != amount {
			t.Errorf("amount at Stryve = %q, want %q", inv.Amount, amount)
		}
	}
	reqs := e.srv.RequestsTo("/payments/invoices/create")
	last := reqs[len(reqs)-1]
	if !strings.HasPrefix(last.ContentType, "multipart/form-data") || !last.HasBearer {
		t.Errorf("create must be multipart with a bearer token: %+v", last)
	}
	if last.Fields["signed_field_names"] != "supplier_reference,amount,transaction_time" {
		t.Errorf("signed_field_names = %q", last.Fields["signed_field_names"])
	}
	// 10:00 UTC on 29 Nov is 12:00 in Cairo (UTC+2).
	if last.Fields["transaction_time"] != "20261129120000" {
		t.Errorf("transaction_time = %q, want Cairo YmdHis", last.Fields["transaction_time"])
	}
	if _, has := last.Fields["mobile_number"]; has {
		t.Error("the create call must not carry a mobile number (research R10)")
	}
}

func TestCreateInvoiceWrongSigningKey(t *testing.T) {
	e := newEnv(t, nil)
	e.cred.SigningKey = "not-the-key"
	_, err := e.cli.CreateInvoice(context.Background(), e.cred, stryve.CreateInvoiceRequest{
		SupplierReference: "D24-SH-1-ABCDEFGH", Amount: money.MustParse("10.00"), ReturnURL: "https://x.example/r"})
	wantCode(t, err, stryve.CodeSignatureRejected)
}

func TestCheckStatus(t *testing.T) {
	e := newEnv(t, nil)
	res := e.create(t, "D24-SH-1-ABCDEFGH", "10.00")
	ctx := context.Background()

	st, err := e.cli.CheckStatus(ctx, e.cred, stryve.InvoiceRef{InvoiceID: res.InvoiceID})
	if err != nil || st.Status != stryve.StatusPending || st.InvoiceID != res.InvoiceID {
		t.Fatalf("pending: %+v, %v", st, err)
	}
	e.srv.SetStatus(res.InvoiceID, "paid")
	st, err = e.cli.CheckStatus(ctx, e.cred, stryve.InvoiceRef{InvoiceID: res.InvoiceID})
	if err != nil || st.Status != stryve.StatusPaid {
		t.Fatalf("paid: %+v, %v", st, err)
	}
	// By reference (adoption lookup).
	st, err = e.cli.CheckStatus(ctx, e.cred, stryve.InvoiceRef{SupplierReference: "D24-SH-1-ABCDEFGH"})
	if err != nil || st.InvoiceID != res.InvoiceID {
		t.Fatalf("by reference: %+v, %v", st, err)
	}
	reqs := e.srv.RequestsTo("/payments/invoices/check-status")
	if ct := reqs[0].ContentType; ct != "application/x-www-form-urlencoded" {
		t.Errorf("check-status content type = %q", ct)
	}
	// Unknown invoice.
	_, err = e.cli.CheckStatus(ctx, e.cred, stryve.InvoiceRef{SupplierReference: "D24-NOPE-1-ZZZZZZZZ"})
	wantCode(t, err, stryve.CodeNotFound)
	if _, err = e.cli.CheckStatus(ctx, e.cred, stryve.InvoiceRef{}); err == nil {
		t.Error("an empty reference must be refused")
	}
}

func TestCheckStatusRefusesAnotherInvoiceID(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"accessToken":"t","expiresIn":3600,"tokenType":"Bearer"}`))
	})
	mux.HandleFunc("/payments/invoices/check-status", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"invoice_id":"someone-elses","status":"paid"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	cli, _ := stryve.New(stryve.Config{BaseURL: srv.URL})
	_, err := cli.CheckStatus(context.Background(), stryve.Credentials{ClientID: "a", ClientSecret: "b", SigningKey: "c"},
		stryve.InvoiceRef{InvoiceID: "ours"})
	wantCode(t, err, stryve.CodeUnexpected)
}

func TestCancelInvoice(t *testing.T) {
	e := newEnv(t, nil)
	res := e.create(t, "D24-SH-1-ABCDEFGH", "10.00")
	if _, err := e.cli.CancelInvoice(context.Background(), e.cred, stryve.InvoiceRef{InvoiceID: res.InvoiceID}); err != nil {
		t.Fatalf("CancelInvoice: %v", err)
	}
	if inv, _ := e.srv.Invoice(res.InvoiceID); inv.Status != "cancelled" {
		t.Errorf("status at Stryve = %q", inv.Status)
	}
	// Cancelling a paid invoice is refused by Stryve and surfaces as a failure.
	paid := e.create(t, "D24-SH-2-ABCDEFGH", "10.00")
	e.srv.SetStatus(paid.InvoiceID, "paid")
	_, err := e.cli.CancelInvoice(context.Background(), e.cred, stryve.InvoiceRef{InvoiceID: paid.InvoiceID})
	wantCode(t, err, stryve.CodeUnexpected)
	if _, err := e.cli.CancelInvoice(context.Background(), e.cred, stryve.InvoiceRef{}); err == nil {
		t.Error("cancel without an invoice id must be refused")
	}
}

func TestCheckNumberAndSignupLink(t *testing.T) {
	e := newEnv(t, nil)
	e.srv.SetStryveUser(canaryMobile, true)
	ctx := context.Background()
	if ok, err := e.cli.CheckNumber(ctx, e.cred, canaryMobile); err != nil || !ok {
		t.Fatalf("known user: %v, %v", ok, err)
	}
	if ok, err := e.cli.CheckNumber(ctx, e.cred, "01112345678"); err != nil || ok {
		t.Fatalf("unknown user: %v, %v", ok, err)
	}
	link, err := e.cli.SignupLink(ctx, e.cred, "01112345678")
	if err != nil || !strings.HasPrefix(link, "https://") {
		t.Fatalf("SignupLink = %q, %v", link, err)
	}
	if ct := e.srv.RequestsTo("/payments/check-number")[0].ContentType; !strings.HasPrefix(ct, "multipart/form-data") {
		t.Errorf("check-number content type = %q", ct)
	}
}

func TestSuccessFalseWith200IsAFailure(t *testing.T) {
	e := newEnv(t, nil)
	e.srv.SetPathMode("/payments/invoices/create", fake.ModeSuccessFalse)
	_, err := e.cli.CreateInvoice(context.Background(), e.cred, stryve.CreateInvoiceRequest{
		SupplierReference: "D24-SH-1-ABCDEFGH", Amount: money.MustParse("10.00"), ReturnURL: "https://x.example/r"})
	wantCode(t, err, stryve.CodeUnexpected)

	// For check-status the same answer reads as "not found" (the probe's pass case),
	// but is still an error: it can never produce a paid result.
	e.srv.SetPathMode("/payments/invoices/check-status", fake.ModeSuccessFalse)
	st, err := e.cli.CheckStatus(context.Background(), e.cred, stryve.InvoiceRef{InvoiceID: "inv-1"})
	wantCode(t, err, stryve.CodeNotFound)
	if st.Status != "" {
		t.Errorf("status = %q on a failed answer", st.Status)
	}
}

func TestFailureModes(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode fake.Mode
		want stryve.Code
	}{
		{"server error", fake.Mode500, stryve.CodeUnavailable},
		{"html body", fake.ModeHTML, stryve.CodeUnavailable},
		{"redirect is not followed", fake.ModeRedirect, stryve.CodeUnexpected},
		{"oversized body", fake.ModeOversized, stryve.CodeUnexpected},
		{"invalid signature", fake.ModeInvalidSignature, stryve.CodeSignatureRejected},
		{"rate limited", fake.Mode429, stryve.CodeRateLimited},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, nil)
			e.cred.AccessToken = "preissued" // skip the token call so the mode hits the call under test
			e.srv.SetPathMode("/payments/invoices/check-status", tc.mode)
			_, err := e.cli.CheckStatus(context.Background(), e.cred, stryve.InvoiceRef{InvoiceID: "inv-1"})
			wantCode(t, err, tc.want)
			if tc.mode == fake.ModeRedirect {
				for _, r := range e.srv.Requests() {
					if r.Path == "/elsewhere" {
						t.Fatal("the redirect was followed")
					}
				}
			}
			if tc.mode == fake.Mode429 {
				var se *stryve.Error
				if !asError(err, &se) || se.RetryAfter != 7*time.Second {
					t.Errorf("RetryAfter = %+v", se)
				}
			}
		})
	}
}

func asError(err error, target **stryve.Error) bool {
	for err != nil {
		if se, ok := err.(*stryve.Error); ok {
			*target = se
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

func TestTimeoutIsUnavailable(t *testing.T) {
	e := newEnv(t, func(c *stryve.Config) { c.Timeout = 150 * time.Millisecond })
	e.srv.SlowFor = 2 * time.Second
	e.srv.SetPathMode("/oauth2/token", fake.ModeSlow)
	_, err := e.cli.Token(context.Background(), e.cred)
	wantCode(t, err, stryve.CodeUnavailable)
}

func TestContextCancellationIsNotAStryveFailure(t *testing.T) {
	e := newEnv(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := e.cli.Token(ctx, e.cred)
	if err == nil || stryve.CodeOf(err) != "" {
		t.Fatalf("err = %v, want the context error", err)
	}
}

func TestExpiredTokenIsRefreshedOnceOn401(t *testing.T) {
	e := newEnv(t, nil)
	var stored []stryve.Token
	e.cred.AccessToken = "stale-token"
	e.cred.OnToken = func(tk stryve.Token) { stored = append(stored, tk) }
	res := e.create(t, "D24-SH-1-ABCDEFGH", "10.00")
	if res.InvoiceID == "" {
		t.Fatal("create failed")
	}
	if n := len(e.srv.RequestsTo("/oauth2/token")); n != 1 {
		t.Errorf("token requests = %d, want 1", n)
	}
	if n := len(e.srv.RequestsTo("/payments/invoices/create")); n != 2 {
		t.Errorf("create requests = %d, want 2 (one 401, one retry)", n)
	}
	if len(stored) != 1 || stored[0].AccessToken == "" {
		t.Fatalf("OnToken calls = %d", len(stored))
	}
}

func TestTokenNearExpiryIsReplacedBeforeUse(t *testing.T) {
	e := newEnv(t, nil)
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	e.cred.AccessToken = "still-valid-for-hours"
	e.cred.TokenExpiresAt = now.Add(3 * time.Hour) // inside the one-day margin
	e.create(t, "D24-SH-1-ABCDEFGH", "10.00")
	if n := len(e.srv.RequestsTo("/oauth2/token")); n != 1 {
		t.Errorf("token requests = %d, want 1 proactive refresh", n)
	}
	if n := len(e.srv.RequestsTo("/payments/invoices/create")); n != 1 {
		t.Errorf("create requests = %d, want 1", n)
	}
}

func TestLimiterRefusalMakesNoHTTPCall(t *testing.T) {
	var now time.Time = time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	lim := stryve.NewLimiter(stryve.LimiterConfig{GlobalRPM: 20, GlobalBuyerReserve: 10, ConnRPM: 20, ConnBuyerReserve: 10, Now: func() time.Time { return now }})
	e := newEnv(t, func(c *stryve.Config) { c.Limiter = lim; c.Now = func() time.Time { return now } })
	e.withToken(t)
	e.srv.Remaining = 40
	// 10 background slots (20 minus the 10 reserved for buyers), each a real call.
	for i := 0; i < 10; i++ {
		_, err := e.cli.CheckStatus(context.Background(), e.cred, stryve.InvoiceRef{InvoiceID: "inv-1"})
		wantCode(t, err, stryve.CodeNotFound)
	}
	before := len(e.srv.Requests())
	_, err := e.cli.CheckStatus(context.Background(), e.cred, stryve.InvoiceRef{InvoiceID: "inv-1"})
	wantCode(t, err, stryve.CodeRateLimited)
	if len(e.srv.Requests()) != before {
		t.Error("a limited call still reached Stryve")
	}
	// The buyer reserve is still available.
	_, err = e.cli.CheckStatus(stryve.WithPriority(context.Background(), stryve.BuyerInitiated), e.cred, stryve.InvoiceRef{InvoiceID: "inv-1"})
	wantCode(t, err, stryve.CodeNotFound)
}

func TestLowRemainingPausesEverything(t *testing.T) {
	now := time.Date(2026, 11, 29, 10, 0, 20, 0, time.UTC)
	lim := stryve.NewLimiter(stryve.LimiterConfig{Now: func() time.Time { return now }})
	e := newEnv(t, func(c *stryve.Config) { c.Limiter = lim; c.Now = func() time.Time { return now } })
	e.withToken(t)
	e.srv.Remaining = 3
	_, err := e.cli.CheckStatus(context.Background(), e.cred, stryve.InvoiceRef{InvoiceID: "inv-1"})
	wantCode(t, err, stryve.CodeNotFound) // that call went through and reported 3 left
	before := len(e.srv.Requests())
	_, err = e.cli.CheckStatus(context.Background(), e.cred, stryve.InvoiceRef{InvoiceID: "inv-1"})
	wantCode(t, err, stryve.CodeRateLimited)
	if len(e.srv.Requests()) != before {
		t.Error("calls continued after Stryve reported 3 requests left")
	}
}

func TestBreakerOpensAfterRepeatedFailures(t *testing.T) {
	e := newEnv(t, func(c *stryve.Config) { c.BreakerThreshold = 3; c.BreakerOpenFor = time.Minute })
	e.cred.AccessToken = "preissued"
	e.srv.SetMode(fake.Mode500)
	for i := 0; i < 3; i++ {
		_, err := e.cli.CheckStatus(context.Background(), e.cred, stryve.InvoiceRef{InvoiceID: "inv-1"})
		wantCode(t, err, stryve.CodeUnavailable)
	}
	before := len(e.srv.Requests())
	_, err := e.cli.CheckStatus(context.Background(), e.cred, stryve.InvoiceRef{InvoiceID: "inv-1"})
	wantCode(t, err, stryve.CodeUnavailable)
	if len(e.srv.Requests()) != before {
		t.Error("the open breaker still sent a request")
	}
	// Another connection has its own breaker.
	other := e.cred
	other.ConnectionID = 12
	e.srv.SetMode(fake.ModeOK)
	if _, err := e.cli.CheckStatus(context.Background(), other, stryve.InvoiceRef{InvoiceID: "inv-1"}); stryve.CodeOf(err) == stryve.CodeUnavailable {
		t.Errorf("connection 12 was blocked by connection 11's breaker: %v", err)
	}
}

func TestNoSecretReachesLogsOrErrors(t *testing.T) {
	e := newEnv(t, nil)
	e.srv.SetStryveUser(canaryMobile, true)
	ctx := context.Background()
	res := e.create(t, "D24-SH-1-ABCDEFGH", "10.00")
	_, _ = e.cli.CheckStatus(ctx, e.cred, stryve.InvoiceRef{InvoiceID: res.InvoiceID})
	_, _ = e.cli.CheckNumber(ctx, e.cred, canaryMobile)
	_, _ = e.cli.CheckStatus(ctx, e.cred, stryve.InvoiceRef{InvoiceID: "missing"})
	bad := e.cred
	bad.ClientSecret = canarySecret + "-wrong"
	_, err := e.cli.Token(ctx, bad)

	tk, _ := e.cli.Token(ctx, e.cred)
	tok := tk.AccessToken

	out := e.logs.String() + fmt.Sprint(err) + fmt.Sprintf("%v %+v %#v", e.cred, e.cred, e.cred)
	for _, secret := range []string{canaryID, canarySecret, canaryKey, canaryMobile, tok, res.RedirectURL, "Bearer"} {
		if secret != "" && strings.Contains(out, secret) {
			t.Errorf("output leaks %q:\n%s", secret, out)
		}
	}
	if !strings.Contains(e.logs.String(), "stryve call") {
		t.Error("expected call log lines")
	}
}

func TestNewRejectsBadBaseURL(t *testing.T) {
	for _, u := range []string{"", "ftp://x.example", "https://user:pw@x.example", "not a url", "/relative"} {
		if _, err := stryve.New(stryve.Config{BaseURL: u}); err == nil {
			t.Errorf("BaseURL %q was accepted", u)
		}
	}
}

func TestRevokedTokenIsRefreshedTransparently(t *testing.T) {
	e := newEnv(t, nil)
	e.withToken(t)
	e.srv.RevokeTokens() // Stryve invalidated the cached token
	res := e.create(t, "D24-SH-1-ABCDEFGH", "10.00")
	if res.InvoiceID == "" {
		t.Fatal("create failed after the token was revoked")
	}
	if n := len(e.srv.RequestsTo("/payments/invoices/create")); n != 2 {
		t.Errorf("create requests = %d, want 2 (401 then retry)", n)
	}
}

func TestLookupByReferenceFindsAnExistingInvoice(t *testing.T) {
	e := newEnv(t, nil)
	e.srv.AddInvoice(fake.Invoice{ID: "inv-existing", SupplierReference: "D24-SH-9-ZZZZZZZZ", Amount: "10.00", Status: "pending", ClientID: canaryID})
	st, err := e.cli.CheckStatus(context.Background(), e.cred, stryve.InvoiceRef{SupplierReference: "D24-SH-9-ZZZZZZZZ"})
	if err != nil || st.InvoiceID != "inv-existing" {
		t.Fatalf("lookup = %+v, %v", st, err)
	}
	inv, ok := e.srv.InvoiceByReference("D24-SH-9-ZZZZZZZZ")
	if !ok || inv.ID != "inv-existing" {
		t.Fatalf("InvoiceByReference = %+v, %v", inv, ok)
	}
	if _, ok := e.srv.InvoiceByReference("D24-NONE"); ok {
		t.Error("found an invoice that does not exist")
	}
}

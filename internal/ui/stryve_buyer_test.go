package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx/authctxtest"
	"github.com/moqasem061-dot/dawa24/internal/platform/rbac"
)

const invoicePublicID = "11aa22bb-3333-4444-8555-66778899aabb"

type buyerInvoices struct {
	supplierpay.InvoiceReadRepository
	invoice      supplierpay.InvoiceWork
	tokenHash    []byte
	consumed     bool
	switched     *supplierpay.SwitchPaymentRequest
	refundAction *supplierpay.RefundRequest
}

func (b *buyerInvoices) RefundAction(_ context.Context, in supplierpay.RefundRequest) (*supplierpay.InvoiceWork, error) {
	b.refundAction = &in
	return nil, nil
}

func (b *buyerInvoices) SwitchPayment(_ context.Context, in supplierpay.SwitchPaymentRequest, _ func(context.Context, pgx.Tx, supplierpay.Invoice) error) error {
	b.switched = &in
	return nil
}

func (b *buyerInvoices) BuyerInvoice(_ context.Context, org int64, id string) (*supplierpay.InvoiceWork, error) {
	if org != b.invoice.BuyerOrgID || id != invoicePublicID {
		return nil, nil
	}
	copy := b.invoice
	return &copy, nil
}
func (b *buyerInvoices) ConsumeReturn(_ context.Context, lookup supplierpay.ReturnLookup) (*supplierpay.InvoiceWork, error) {
	if b.consumed || lookup.BuyerOrgID != b.invoice.BuyerOrgID || string(lookup.Hash) != string(b.tokenHash) {
		return nil, nil
	}
	b.consumed = true
	return &b.invoice, nil
}

type noReturnCheck struct {
	supplierpay.InvoiceWorkRepository
	calls int
}

type buyerNumbersStub struct {
	resolveCalls int
	found        bool
}

func (b *buyerNumbersStub) Resolve(context.Context, supplierpay.Invoice, int64) (supplierpay.NumberAnswer, error) {
	b.resolveCalls++
	return supplierpay.NumberAnswer{Found: b.found}, nil
}
func (b *buyerNumbersStub) Confirm(context.Context, supplierpay.Invoice, int64, string) (supplierpay.NumberAnswer, error) {
	return supplierpay.NumberAnswer{Found: b.found}, nil
}
func (b *buyerNumbersStub) Confirmed(context.Context, supplierpay.Invoice) (bool, error) {
	return b.found, nil
}
func (b *buyerNumbersStub) Change(context.Context, supplierpay.NumberTarget, string) error {
	return nil
}

func (w *noReturnCheck) ClaimCheck(context.Context, supplierpay.CheckRequest, time.Time) (*supplierpay.InvoiceWork, error) {
	w.calls++
	return nil, nil
}

func buyerStryveHarness() (*UIHandler, *buyerInvoices, *noReturnCheck, chi.Router) {
	repo := &buyerInvoices{invoice: supplierpay.InvoiceWork{Invoice: supplierpay.Invoice{ID: 5, PublicID: invoicePublicID, BuyerOrgID: 10, SupplierOrgID: 20, Status: supplierpay.StatusAwaitingPayment, OrderID: 99}, RedirectURL: "https://pay.example/pay/5"}}
	checks := &noReturnCheck{}
	h := &UIHandler{supplierInvoices: supplierpay.NewInvoiceService(supplierpay.InvoiceDeps{Read: repo, Work: checks, AlternativeRepo: repo, Numbers: &buyerNumbersStub{found: true}, PayHosts: []string{"pay.example"}})}
	h.supplierInvoices.Refunds = &supplierpay.RefundService{Invoices: h.supplierInvoices, Repo: repo}
	r := chi.NewRouter()
	h.registerCustomerStryveRoutes(r)
	r.Get("/payments/stryve/return/{token}", h.CustomerStryveReturn)
	return h, repo, checks, r
}

func TestStryveGoRejectsUnsafeURLs(t *testing.T) {
	_, repo, _, router := buyerStryveHarness()
	actor := authctxtest.ActorForRole("org_owner", rbac.ScopePharmacy)
	actor.OrganizationID, actor.OrgID = 10, 10
	for _, target := range []string{"https://evil.example/pay", "http://pay.example/pay", "//pay.example/pay", "https://user@pay.example/pay", "https://pay.example/pay#fragment"} {
		repo.invoice.RedirectURL = target
		req := httptest.NewRequest("GET", "/customer/orders/"+invoicePublicID+"/stryve/go", nil).WithContext(authctx.WithActor(context.Background(), actor))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("unsafe URL got %d", w.Code)
		}
	}
}

func TestStryveGoURLIsDataAndResponseIsPrivate(t *testing.T) {
	_, _, _, router := buyerStryveHarness()
	actor := authctxtest.ActorForRole("org_owner", rbac.ScopePharmacy)
	actor.OrganizationID, actor.OrgID = 10, 10
	req := httptest.NewRequest("GET", "/customer/orders/"+invoicePublicID+"/stryve/go", nil).WithContext(authctx.WithActor(context.Background(), actor))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `data-href="https://pay.example/pay/5"`) {
		t.Fatal("missing safe navigation link")
	}
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("payment response may leak")
	}
	script := strings.Split(w.Body.String(), "<script")[1]
	if strings.Contains(script, "https://pay.example") {
		t.Fatal("URL interpolated into script")
	}
}

func TestStryveReturnUnknownForeignAndReplayAreNeutral(t *testing.T) {
	_, repo, checks, router := buyerStryveHarness()
	token, hash, _ := supplierpay.NewReturnToken()
	repo.tokenHash = hash
	actor := authctxtest.ActorForRole("org_owner", rbac.ScopePharmacy)
	actor.OrganizationID, actor.OrgID = 11, 11
	visit := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/payments/stryve/return/"+token, nil).WithContext(authctx.WithActor(context.Background(), actor))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	unknown := visit("zzzzzzzzzzzzzzzzzzzzzz")
	foreign := visit(token)
	if foreign.Body.String() != unknown.Body.String() || checks.calls != 0 || repo.consumed {
		t.Fatal("foreign token changed state or disclosed invoice")
	}
	actor.OrganizationID, actor.OrgID = 10, 10
	if own := visit(token); own.Code != 303 || own.Header().Get("Location") != "/orders/99" {
		t.Fatal("own return did not check and return locally")
	}
	replay := visit(token)
	if replay.Body.String() != unknown.Body.String() || checks.calls != 1 {
		t.Fatal("replay was not neutral")
	}
}

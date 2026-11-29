package ui

import (
	"context"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx/authctxtest"
	"github.com/moqasem061-dot/dawa24/internal/platform/rbac"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
	"net/http/httptest"
	"testing"
)

func (r *webhookRepoStub) ReturnConnection(context.Context, int64, int64) (*supplierpay.SignalConnection, error) {
	return &supplierpay.SignalConnection{ID: 1, OrganizationID: 20}, nil
}
func TestStryveOwnedReturnVerifiesSignalBeforeNormalCheck(t *testing.T) {
	for _, kind := range []string{"valid", "invalid", "mismatch"} {
		t.Run(kind, func(t *testing.T) {
			h, buyer, checks, router := buyerStryveHarness()
			repo := &webhookRepoStub{}
			h.supplierInvoices.Signals = &supplierpay.SignalService{Repo: repo, Clock: supplierpay.SystemClock{}, Keys: func(context.Context, supplierpay.SignalConnection) ([]stryve.SignalKey, error) {
				return []stryve.SignalKey{{Secret: "webhook-test-key"}}, nil
			}}
			token, hash, err := supplierpay.NewReturnToken()
			if err != nil {
				t.Fatal(err)
			}
			buyer.tokenHash = hash
			buyer.invoice.SupplierReference = "D24-ref"
			buyer.invoice.StryveInvoiceID = "remote"
			buyer.invoice.Amount = money.FromMinor(123455)
			values := webhookValues()
			outcome := "checked"
			if kind == "invalid" {
				values.Set("signature", "bad")
				outcome = "bad_signature"
			}
			if kind == "mismatch" {
				values.Set("amount", "1")
				signWebhookValues(values)
				outcome = "amount_mismatch"
			}
			actor := authctxtest.ActorForRole("org_owner", rbac.ScopePharmacy)
			actor.OrganizationID, actor.OrgID = 10, 10
			req := httptest.NewRequest("GET", "/payments/stryve/return/"+token+"?"+values.Encode(), nil).WithContext(authctx.WithActor(context.Background(), actor))
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != 303 || checks.calls != 1 || len(repo.records) != 1 || repo.records[0].Outcome != outcome {
				t.Fatalf("status=%d checks=%d receipts=%+v", w.Code, checks.calls, repo.records)
			}
			if w.Header().Get("Referrer-Policy") != "no-referrer" {
				t.Fatal("missing referrer policy")
			}
		})
	}
}

func TestStryveSignalJSONKeepsExactNumbersAndRejectsDuplicates(t *testing.T) {
	values, err := decodeSignalJSON([]byte(`{"amount":123455,"paid":true,"invoice":{"id":"remote"},"supplier_reference":"D24-ref"}`))
	if err != nil || values.Get("amount") != "123455" || values.Get("paid") != "1" {
		t.Fatalf("decoded: %v %v", values, err)
	}
	for _, body := range []string{`{"amount":"1","amount":"2"}`, `{"amount":[]}`, `{} {}`} {
		if _, err := decodeSignalJSON([]byte(body)); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
}

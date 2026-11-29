package ui

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"github.com/go-chi/chi/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/httpx"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type webhookRepoStub struct {
	supplierpay.SignalRepository
	unknown bool
	records []supplierpay.SignalRecord
}

func (r *webhookRepoStub) ResolveCallback(context.Context, []byte) (*supplierpay.SignalConnection, error) {
	if r.unknown {
		return nil, nil
	}
	return &supplierpay.SignalConnection{ID: 1, OrganizationID: 2}, nil
}
func (r *webhookRepoStub) FindSignalInvoice(_ context.Context, _ supplierpay.SignalConnection, ref, remote string) (*supplierpay.InvoiceWork, error) {
	if ref != "D24-ref" || remote != "remote" {
		return nil, nil
	}
	return &supplierpay.InvoiceWork{Invoice: supplierpay.Invoice{ID: 4, Amount: money.FromMinor(123455)}}, nil
}
func (r *webhookRepoStub) RecordSignal(_ context.Context, in supplierpay.SignalRecord) (bool, error) {
	r.records = append(r.records, in)
	return false, nil
}
func webhookValues() url.Values {
	v := url.Values{"amount": {"123455"}, "paid": {"1"}, "supplier_reference": {"D24-ref"}, "stryve_invoice_id": {"remote"}, "transaction_time": {"20230820144312"}, "signed_field_names": {"amount,paid,supplier_reference,stryve_invoice_id,transaction_time"}}
	signWebhookValues(v)
	return v
}
func signWebhookValues(v url.Values) {
	var parts []string
	for _, f := range strings.Split(v.Get("signed_field_names"), ",") {
		parts = append(parts, f+"="+v.Get(f))
	}
	mac := hmac.New(sha256.New, []byte("webhook-test-key"))
	mac.Write([]byte(strings.Join(parts, ",")))
	v.Set("signature", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
}
func TestStryveWebhookContract(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		outcome string
	}{{"valid", 200, "checked"}, {"unknown token", 400, "unknown_token"}, {"bad signature", 400, "bad_signature"}, {"weak fields", 400, "weak_fields"}, {"foreign reference", 200, "unknown_reference"}, {"amount mismatch", 200, "amount_mismatch"}, {"oversize", 413, ""}} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &webhookRepoStub{unknown: tc.name == "unknown token"}
			signals := &supplierpay.SignalService{Repo: repo, Clock: supplierpay.SystemClock{}, Keys: func(context.Context, supplierpay.SignalConnection) ([]stryve.SignalKey, error) {
				return []stryve.SignalKey{{Secret: "webhook-test-key"}}, nil
			}}
			v := webhookValues()
			switch tc.name {
			case "bad signature":
				v.Set("signature", "bad")
			case "weak fields":
				v.Set("signed_field_names", "amount,paid,supplier_reference,stryve_invoice_id")
				signWebhookValues(v)
			case "foreign reference":
				v.Set("supplier_reference", "foreign")
				signWebhookValues(v)
			case "amount mismatch":
				v.Set("amount", "1")
				signWebhookValues(v)
			}
			body := v.Encode()
			if tc.name == "oversize" {
				body = strings.Repeat("x", 65537)
			}
			router := chi.NewRouter()
			router.Post("/webhooks/stryve/{callback_token}", newStryveWebhookHandler(signals, nil).ServeHTTP)
			req := httptest.NewRequest(http.MethodPost, "/webhooks/stryve/"+strings.Repeat("a", 43)+"?lang=en", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			httpx.Locale(router).ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			if len(w.Result().Cookies()) != 0 {
				t.Fatal("callback sets cookies")
			}
			if tc.outcome != "" && (len(repo.records) != 1 || repo.records[0].Outcome != tc.outcome) {
				t.Fatalf("receipts=%+v", repo.records)
			}
		})
	}
}
func TestStryveWebhookRateLimit(t *testing.T) {
	repo := &webhookRepoStub{unknown: true}
	signals := &supplierpay.SignalService{Repo: repo, Clock: supplierpay.SystemClock{}}
	router := chi.NewRouter()
	router.Post("/webhooks/stryve/{callback_token}", newStryveWebhookHandler(signals, nil).ServeHTTP)
	for i := 0; i < 121; i++ {
		req := httptest.NewRequest("POST", "/webhooks/stryve/"+strings.Repeat("a", 43)+"?lang=en", strings.NewReader(""))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		httpx.Locale(router).ServeHTTP(w, req)
		if i == 120 && w.Code != 429 {
			t.Fatalf("rate status=%d", w.Code)
		}
	}
}

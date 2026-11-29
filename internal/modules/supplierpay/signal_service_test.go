package supplierpay

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
	"net/url"
	"strings"
	"testing"
)

type signalRepoStub struct {
	SignalRepository
	record SignalRecord
}

func (r *signalRepoStub) RecordSignal(_ context.Context, in SignalRecord) (bool, error) {
	r.record = in
	return in.Outcome == "amount_mismatch", nil
}
func (r *signalRepoStub) FindSignalInvoice(context.Context, SignalConnection, string, string) (*InvoiceWork, error) {
	return &InvoiceWork{Invoice: Invoice{ID: 4, ConnectionID: 1, SupplierOrgID: 2, Amount: money.FromMinor(123455)}}, nil
}
func TestSignalServiceNeverTrustsPaidAndComparesExactAmount(t *testing.T) {
	repo := &signalRepoStub{}
	svc := &SignalService{Repo: repo, Clock: SystemClock{}, Keys: func(context.Context, SignalConnection) ([]stryve.SignalKey, error) {
		return []stryve.SignalKey{{Secret: "test-key"}}, nil
	}}
	target := SignalConnection{ID: 1, OrganizationID: 2}
	// Server callback exactly as Stryve documents it: EGP with decimals, no
	// invoice id among the signed fields.
	values := url.Values{"amount": {"1234.55"}, "paid": {"1"}, "supplier_reference": {"D24-ref"}, "transaction_time": {"20261121120500"}, "signed_field_names": {stryve.CallbackSignedFields}}
	signServiceTest(values)
	if ok, err := svc.Receive(context.Background(), target, nil, "callback", values, nil); err != nil || !ok || repo.record.Outcome != "checked" || !repo.record.Enqueue {
		t.Fatalf("valid: %v %v %+v", ok, err, repo.record)
	}
	values.Set("amount", "1234.56")
	signServiceTest(values)
	if _, err := svc.Receive(context.Background(), target, nil, "callback", values, nil); err != nil || repo.record.Outcome != "amount_mismatch" {
		t.Fatalf("mismatch: %v %+v", err, repo.record)
	}
	values.Set("amount", "123455") // piastres are not Stryve's unit
	signServiceTest(values)
	if _, err := svc.Receive(context.Background(), target, nil, "callback", values, nil); err != nil || repo.record.Outcome != "amount_mismatch" {
		t.Fatal("minor-unit amount accepted as EGP")
	}
	values.Set("signature", "invalid")
	if ok, err := svc.Receive(context.Background(), target, nil, "callback", values, nil); err != nil || ok || repo.record.Enqueue {
		t.Fatal("invalid callback queued")
	}
	invoice := &InvoiceWork{Invoice: Invoice{ID: 4, ConnectionID: 1, SupplierOrgID: 2}}
	if ok, err := svc.Receive(context.Background(), target, invoice, "return", values, nil); err != nil || !ok || !repo.record.Enqueue {
		t.Fatal("invalid owned return failed normal check")
	}
	// A valid browser return signs stryve_invoice_id too.
	ret := url.Values{"amount": {"1234.55"}, "paid": {"1"}, "supplier_reference": {"D24-ref"}, "stryve_invoice_id": {"remote"}, "transaction_time": {"20261121120500"}, "signed_field_names": {stryve.ReturnSignedFields}}
	signServiceTest(ret)
	owned := &InvoiceWork{Invoice: Invoice{ID: 4, ConnectionID: 1, SupplierOrgID: 2, SupplierReference: "D24-ref", StryveInvoiceID: "remote", Amount: money.FromMinor(123455)}}
	if ok, err := svc.Receive(context.Background(), target, owned, "return", ret, nil); err != nil || !ok || repo.record.Outcome != "checked" {
		t.Fatalf("valid return: %v %v %+v", ok, err, repo.record)
	}
}

func signServiceTest(v url.Values) {
	var pairs []string
	for _, f := range strings.Split(v.Get("signed_field_names"), ",") {
		pairs = append(pairs, f+"="+v.Get(f))
	}
	mac := hmac.New(sha256.New, []byte("test-key"))
	mac.Write([]byte(strings.Join(pairs, ",")))
	v.Set("signature", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
}

package supplierpay

import (
	"testing"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

func TestInvoiceAdoptionFailsClosed(t *testing.T) {
	now := time.Now()
	ours := money.MustParse("1500.00")
	for _, tc := range []struct {
		name     string
		timeout  *time.Time
		attempts int
		res      stryve.StatusResult
		ok       bool
	}{
		// Documented answer: id, status and amount only, no reference or URL.
		{"documented answer after timeout", &now, 1, stryve.StatusResult{InvoiceID: "remote-1", Status: stryve.StatusPending, Amount: ours, HasAmount: true}, true},
		{"after a failed attempt", nil, 2, stryve.StatusResult{InvoiceID: "remote-1", Status: stryve.StatusOverdue}, true},
		{"never attempted", nil, 0, stryve.StatusResult{InvoiceID: "remote-1", Status: stryve.StatusPending}, false},
		{"missing id", &now, 1, stryve.StatusResult{Status: stryve.StatusPending}, false},
		{"unknown status", &now, 1, stryve.StatusResult{InvoiceID: "remote-1", Status: "weird"}, false},
		{"other amount", &now, 1, stryve.StatusResult{InvoiceID: "remote-1", Status: stryve.StatusPending, Amount: money.MustParse("1500.01"), HasAmount: true}, false},
		{"foreign reference", &now, 1, stryve.StatusResult{InvoiceID: "remote-1", Status: stryve.StatusPending, SupplierReference: "D24-2-ABCDEFGH"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := adoptInvoice(Invoice{SupplierReference: "D24-1-ABCDEFGH", Amount: ours, CreateTimedOutAt: tc.timeout, CreateAttempts: tc.attempts}, tc.res)
			if (err == nil) != tc.ok {
				t.Fatalf("adopt err=%v, want success=%v", err, tc.ok)
			}
		})
	}
}

func TestStatusCodeMapping(t *testing.T) {
	work := InvoiceWork{Invoice: Invoice{Amount: money.MustParse("1500.00")}}
	for _, tc := range []struct {
		res  stryve.StatusResult
		paid bool
		code string
	}{
		{stryve.StatusResult{Status: stryve.StatusPaid, Amount: money.MustParse("1500.00"), HasAmount: true}, true, ""},
		{stryve.StatusResult{Status: stryve.StatusPaid}, true, ""},
		{stryve.StatusResult{Status: stryve.StatusPaid, Amount: money.MustParse("1499.99"), HasAmount: true}, false, CodeAmountMismatch},
		{stryve.StatusResult{Status: stryve.StatusPending}, false, ""},
		{stryve.StatusResult{Status: stryve.StatusOverdue}, false, ""},
		{stryve.StatusResult{Status: stryve.StatusProcessing}, false, ""},
		{stryve.StatusResult{Status: stryve.StatusWaitingSettlement}, false, ""},
		{stryve.StatusResult{Status: stryve.StatusPartiallyPaid}, false, "remote_partially_paid"},
		{stryve.StatusResult{Status: stryve.StatusRejected}, false, "remote_rejected"},
		{stryve.StatusResult{Status: stryve.StatusCancelled}, false, "remote_cancelled"},
		{stryve.StatusResult{Status: "mystery"}, false, CodeUnknownStatus},
	} {
		paid, code := statusCode(work, tc.res)
		if paid != tc.paid || code != tc.code {
			t.Errorf("%s: got paid=%v code=%q, want %v %q", tc.res.Status, paid, code, tc.paid, tc.code)
		}
	}
}

func TestPayURLValidation(t *testing.T) {
	for _, raw := range []string{"http://pay.example/pay", "//pay.example/pay", "https://user:pass@pay.example/pay", "https://pay.example.evil/pay", "https://pay.example/pay#secret", "https://pay.example:443/pay"} {
		if _, err := ValidatePayURL(raw, []string{"pay.example"}); err == nil {
			t.Errorf("accepted forbidden redirect %q", raw)
		}
	}
	if _, err := ValidatePayURL("https://pay.example/pay?invoice=123", []string{"pay.example"}); err != nil {
		t.Fatal(err)
	}
}

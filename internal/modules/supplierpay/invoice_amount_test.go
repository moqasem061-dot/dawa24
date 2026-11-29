package supplierpay

import (
	"testing"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
)

func TestInvoiceAdoptionFailsClosed(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name                string
		timeout             *time.Time
		reference, redirect string
		ok                  bool
	}{
		{"matching after timeout", &now, "D24-1-ABCDEFGH", "https://pay.example/invoice", true},
		{"no recorded timeout", nil, "D24-1-ABCDEFGH", "https://pay.example/invoice", false},
		{"missing reference", &now, "", "https://pay.example/invoice", false},
		{"foreign reference", &now, "D24-2-ABCDEFGH", "https://pay.example/invoice", false},
		{"missing redirect", &now, "D24-1-ABCDEFGH", "", false},
		{"foreign host", &now, "D24-1-ABCDEFGH", "https://evil.example/invoice", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := adoptInvoice(Invoice{SupplierReference: "D24-1-ABCDEFGH", CreateTimedOutAt: tc.timeout}, stryve.StatusResult{InvoiceID: "remote-1", Status: stryve.StatusPending, SupplierReference: tc.reference, RedirectURL: tc.redirect}, []string{"pay.example"})
			if (err == nil) != tc.ok {
				t.Fatalf("adopt err=%v, want success=%v", err, tc.ok)
			}
		})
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

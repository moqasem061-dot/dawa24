package commerce

import (
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

func TestCheckVendorLimits(t *testing.T) {
	amt := func(s string) money.Amount {
		a, err := money.Parse(s)
		if err != nil {
			t.Fatalf("parse %q: %v", s, err)
		}
		return a
	}
	cases := []struct {
		name     string
		net      string
		min, max string
		wantCode string
	}{
		{"inside both", "500.00", "100.00", "1000.00", ""},
		{"exactly min", "100.00", "100.00", "0", ""},
		{"exactly max", "1000.00", "100.00", "1000.00", ""},
		{"below min", "99.99", "100.00", "0", "checkout.vendor_min_not_met"},
		{"above max", "1000.01", "100.00", "1000.00", "checkout.vendor_max_exceeded"},
		{"no max set", "999999.00", "10.00", "0", ""},
		{"no limits", "0.50", "0", "0", ""},
	}
	for _, c := range cases {
		err := checkVendorLimits(7, amt(c.net), VendorOrderLimits{Min: amt(c.min), Max: amt(c.max)})
		if c.wantCode == "" {
			if err != nil {
				t.Errorf("%s: unexpected error %v", c.name, err)
			}
			continue
		}
		ae, ok := apperr.As(err)
		if !ok || ae.Code != c.wantCode {
			t.Errorf("%s: got %v, want code %s", c.name, err, c.wantCode)
		}
	}
}

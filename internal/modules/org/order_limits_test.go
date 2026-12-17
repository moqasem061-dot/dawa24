package org

import (
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

func TestOrderLimitsValid(t *testing.T) {
	amt := func(s string) money.Amount {
		a, err := money.Parse(s)
		if err != nil {
			t.Fatalf("parse %q: %v", s, err)
		}
		return a
	}
	cases := []struct {
		min, max string
		want     bool
	}{
		{"10.00", "0", true},        // no maximum
		{"1000.00", "0", true},      // a minimum above the old 50 default
		{"10.00", "50.00", true},    // both set
		{"50.00", "50.00", true},    // equal
		{"1000.00", "50.00", false}, // maximum below minimum
		{"-1.00", "0", false},       // negative minimum
		{"0", "-5.00", false},       // negative maximum
	}
	for _, c := range cases {
		if got := OrderLimitsValid(amt(c.min), amt(c.max)); got != c.want {
			t.Errorf("OrderLimitsValid(%s, %s) = %v, want %v", c.min, c.max, got, c.want)
		}
	}
}

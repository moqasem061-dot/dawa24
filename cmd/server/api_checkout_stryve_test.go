package main

import (
	"context"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"testing"
)

func TestStryveAPIRejectsForgedUnavailableChoice(t *testing.T) {
	q := &apiQuoteResolver{}
	if err := q.checkStryveChoice(context.Background(), commerce.CheckoutInput{PaymentMethod: "stryve"}); err == nil {
		t.Fatal("unwired Stryve accepted")
	}
	q.stryveEligibility = func(_ context.Context, ids []int64) (supplierpay.Eligibility, error) {
		return supplierpay.Eligibility{Allowed: len(ids) == 1 && ids[0] == 10}, nil
	}
	if err := q.checkStryveChoice(context.Background(), commerce.CheckoutInput{PaymentMethod: "stryve", Items: []commerce.CheckoutLineItem{{VendorOrgID: 20}}}); err == nil {
		t.Fatal("unavailable supplier accepted")
	}
	if err := q.checkStryveChoice(context.Background(), commerce.CheckoutInput{PaymentMethod: "stryve", Items: []commerce.CheckoutLineItem{{VendorOrgID: 10}}}); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"cod", "wallet"} {
		if err := q.checkStryveChoice(context.Background(), commerce.CheckoutInput{PaymentMethod: method}); err != nil {
			t.Fatal("other method affected by Stryve")
		}
	}
}

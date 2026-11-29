package ui

import (
	"context"
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/modules/billing"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
)

type checkoutConnections map[int64]bool

func (c checkoutConnections) ConnectionsReady(context.Context, []int64) (map[int64]bool, error) {
	return c, nil
}

func TestStryveCheckoutRequiresEverySupplierAndSwitch(t *testing.T) {
	for _, tc := range []struct {
		name        string
		on          bool
		connections checkoutConnections
		allowed     bool
	}{
		{"ready", true, checkoutConnections{10: true, 20: true}, true},
		{"platform off", false, checkoutConnections{10: true, 20: true}, false},
		{"supplier unavailable", true, checkoutConnections{10: true, 20: false}, false},
		{"supplier missing", true, checkoutConnections{10: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &UIHandler{supplierInvoices: supplierpay.NewInvoiceService(supplierpay.InvoiceDeps{Enabled: func(context.Context) bool { return tc.on }, Availability: tc.connections})}
			cart := &commerce.Cart{Items: []*commerce.CartItem{{OrganizationID: 10, SupplierName: i18n.Text{"en": "A"}}, {OrganizationID: 20, SupplierName: i18n.Text{"en": "B"}}}}
			methods := []*billing.PlatformPaymentMethod{{ID: "cod"}, {ID: "stryve"}}
			filtered, extras := h.stryveCheckoutMethods(context.Background(), cart, methods, "en")
			found := false
			for _, pm := range filtered {
				if pm.ID == "stryve" {
					found = true
				}
			}
			if found != tc.allowed || extras.StryveAvailable != tc.allowed {
				t.Fatalf("offered=%v allowed=%v", found, tc.allowed)
			}
			if !tc.allowed && len(extras.StryveReasons) == 0 {
				t.Fatal("unavailable checkout has no explanation")
			}
			if got := h.stryveCheckoutAllowed(context.Background(), []commerce.CheckoutLineItem{{VendorOrgID: 10}, {VendorOrgID: 20}}); got != tc.allowed {
				t.Fatal("rendered and server-accepted choices disagree")
			}
		})
	}
}

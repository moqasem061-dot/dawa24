package http

import (
	"encoding/json"
	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	"strings"
	"testing"
)

func TestPaymentIsLastAndNullForOtherMethods(t *testing.T) {
	raw, err := json.Marshal(feedSalesOrder(orgasoftSampleSale()))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(raw), `,"payment":null}`) {
		t.Fatalf("payment not appended last: %s", raw)
	}
}

func TestPurchasePaymentHasAggregateAndIndividualShipments(t *testing.T) {
	ref := "D24-shipment-ABCDEFGH"
	payment := &erp.OrderPayment{PaymentDetails: erp.PaymentDetails{Provider: "stryve", Status: "partially_paid", Amount: "1234.65"}, Shipments: []erp.ShipmentPayment{
		{ShipmentNumber: "100-1", PaymentDetails: erp.PaymentDetails{Provider: "stryve", Status: "paid", Amount: "0.10", InvoiceRef: &ref}},
		{ShipmentNumber: "100-2", PaymentDetails: erp.PaymentDetails{Provider: "stryve", Status: "awaiting_payment", Amount: "1234.55", InvoiceRef: &ref}},
	}}
	raw, err := json.Marshal(feedPurchaseOrder(erp.PurchaseRow{Payment: payment}, 7))
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Payment erp.OrderPayment `json:"payment"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Payment.Amount != "1234.65" || len(wire.Payment.Shipments) != 2 || wire.Payment.Shipments[0].Amount != "0.10" || wire.Payment.InvoiceRef != nil {
		t.Fatalf("incorrect aggregate: %s", raw)
	}
	for _, forbidden := range []string{"mobile_number", "redirect_url", "return_token", "credentials"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatal("private payment field in ERP")
		}
	}
}

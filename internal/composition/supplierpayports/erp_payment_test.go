package supplierpayports

import (
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
	"testing"
)

func TestPurchasePaymentAggregatesExactAmountsAndStates(t *testing.T) {
	refund := money.MustParse("0.10")
	snapshots := []supplierpay.FeedPayment{{ShipmentNumber: "A-1", Status: supplierpay.StatusPaid, Amount: money.MustParse("0.10"), InvoiceRef: "one"}, {ShipmentNumber: "A-2", Status: supplierpay.StatusAwaitingPayment, Amount: money.MustParse("1234.55"), InvoiceRef: "two"}}
	aggregate, err := aggregatePayment(snapshots)
	if err != nil || aggregate.Amount != "1234.65" || aggregate.Status != "partially_paid" || len(aggregate.Shipments) != 2 || aggregate.InvoiceRef != nil {
		t.Fatalf("aggregate=%+v err=%v", aggregate, err)
	}
	snapshots[0].Status = supplierpay.StatusRefundDue
	snapshots[0].RefundAmount = &refund
	snapshots[0].RefundStatus = "disputed"
	aggregate, err = aggregatePayment(snapshots)
	if err != nil || aggregate.Status != "partially_refunded" || aggregate.Refund == nil || aggregate.Refund.Amount != "0.10" || aggregate.Refund.Status != "disputed" {
		t.Fatalf("refund aggregate=%+v err=%v", aggregate, err)
	}
}

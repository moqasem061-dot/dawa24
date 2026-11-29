package supplierpayports

import (
	"context"
	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	supplierpaypg "github.com/moqasem061-dot/dawa24/internal/modules/supplierpay/postgres"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

type ERPPayments struct {
	Repo *supplierpaypg.AdminRepository
}

func NewERPPaymentReader(db *database.DB) ERPPayments {
	return ERPPayments{Repo: supplierpaypg.NewAdminRepository(db)}
}

func (p ERPPayments) ReadPayments(ctx context.Context, in erp.PaymentQuery) (map[int64]*erp.OrderPayment, error) {
	snapshots, err := p.Repo.FeedPayments(ctx, supplierpay.FeedPaymentQuery{OrganizationID: in.OrganizationID, Direction: in.Direction, IDs: in.IDs})
	if err != nil {
		return nil, err
	}
	payments := make(map[int64]*erp.OrderPayment)
	if in.Direction == "sales" {
		for _, snapshot := range snapshots {
			payments[snapshot.ShipmentID] = &erp.OrderPayment{PaymentDetails: paymentDetails(snapshot)}
		}
		return payments, nil
	}
	byOrder := map[int64][]supplierpay.FeedPayment{}
	for _, snapshot := range snapshots {
		byOrder[snapshot.OrderID] = append(byOrder[snapshot.OrderID], snapshot)
	}
	for orderID, group := range byOrder {
		payment, err := aggregatePayment(group)
		if err != nil {
			return nil, err
		}
		payments[orderID] = payment
	}
	return payments, nil
}

func paymentDetails(snapshot supplierpay.FeedPayment) erp.PaymentDetails {
	details := erp.PaymentDetails{Provider: "stryve", Status: string(snapshot.Status), Amount: snapshot.Amount.String(), PaidAt: snapshot.PaidAt}
	if snapshot.InvoiceRef != "" {
		ref := snapshot.InvoiceRef
		details.InvoiceRef = &ref
	}
	if snapshot.RefundAmount != nil {
		details.Refund = &erp.PaymentRefund{Amount: snapshot.RefundAmount.String(), Status: snapshot.RefundStatus}
	}
	return details
}

func aggregatePayment(group []supplierpay.FeedPayment) (*erp.OrderPayment, error) {
	payment := &erp.OrderPayment{PaymentDetails: erp.PaymentDetails{Provider: "stryve"}}
	total, refund := money.Zero, money.Zero
	states := make([]supplierpay.InvoiceStatus, 0, len(group))
	refundStatus := ""
	for _, snapshot := range group {
		var err error
		total, err = total.Add(snapshot.Amount)
		if err != nil {
			return nil, err
		}
		details := paymentDetails(snapshot)
		payment.Shipments = append(payment.Shipments, erp.ShipmentPayment{ShipmentNumber: snapshot.ShipmentNumber, PaymentDetails: details})
		states = append(states, snapshot.Status)
		if snapshot.PaidAt != nil && (payment.PaidAt == nil || snapshot.PaidAt.After(*payment.PaidAt)) {
			paidAt := *snapshot.PaidAt
			payment.PaidAt = &paidAt
		}
		if snapshot.RefundAmount != nil {
			refund, err = refund.Add(*snapshot.RefundAmount)
			if err != nil {
				return nil, err
			}
			refundStatus = combinedRefundStatus(refundStatus, snapshot.RefundStatus)
		}
	}
	payment.Amount = total.String()
	payment.Status = aggregatePaymentStatus(states)
	if payment.Status != "paid" {
		payment.PaidAt = nil
	}
	if refundStatus != "" {
		payment.Refund = &erp.PaymentRefund{Amount: refund.String(), Status: refundStatus}
	}
	return payment, nil
}

func aggregatePaymentStatus(states []supplierpay.InvoiceStatus) string {
	derived := supplierpay.DerivePaymentStatus(states)
	if derived != supplierpay.PaymentUnpaid {
		return string(derived)
	}
	// Prefer the action needed before payment over an already open sibling.
	for _, candidate := range []supplierpay.InvoiceStatus{supplierpay.StatusNeedsConnection, supplierpay.StatusPreparing, "not_open", supplierpay.StatusAwaitingPayment} {
		for _, state := range states {
			if state == candidate {
				return string(candidate)
			}
		}
	}
	return "cancelled"
}

func combinedRefundStatus(a, b string) string {
	for _, status := range []string{"disputed", "due", "refunded"} {
		if a == status || b == status {
			return status
		}
	}
	return ""
}

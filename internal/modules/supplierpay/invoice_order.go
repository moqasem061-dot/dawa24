package supplierpay

import (
	"context"
	"github.com/jackc/pgx/v5"
)

func (s *InvoiceService) LockPaymentOrder(ctx context.Context, tx pgx.Tx, invoice Invoice) error {
	return s.Orders.LockPaymentOrder(ctx, tx, OrderPaymentTarget{OrderID: invoice.OrderID, BuyerOrgID: invoice.BuyerOrgID})
}

// SyncOrderPayment includes shipments whose supplier has not accepted yet; a
// missing invoice must not make the first paid shipment settle the whole order.
func (s *InvoiceService) SyncOrderPayment(ctx context.Context, tx pgx.Tx, invoice Invoice) error {
	target := OrderPaymentTarget{OrderID: invoice.OrderID, BuyerOrgID: invoice.BuyerOrgID}
	ids, err := s.Orders.ActiveShipmentIDs(ctx, tx, target)
	if err != nil {
		return err
	}
	byShipment, err := s.Work.OrderInvoiceStatuses(ctx, tx, invoice)
	if err != nil {
		return err
	}
	alternatives, err := s.Orders.AlternativeStatuses(ctx, tx, target)
	if err != nil {
		return err
	}
	for id, status := range alternatives {
		byShipment[id] = status
	}
	states := make([]InvoiceStatus, 0, len(ids))
	for _, id := range ids {
		states = append(states, byShipment[id])
		delete(byShipment, id)
	}
	for _, status := range byShipment {
		if status == StatusPaid || status == StatusRefundDue || status == StatusRefunded {
			states = append(states, status)
		}
	}
	return s.Orders.SetPaymentStatus(ctx, tx, OrderPaymentChange{OrderPaymentTarget: target, Status: string(DerivePaymentStatus(states))})
}

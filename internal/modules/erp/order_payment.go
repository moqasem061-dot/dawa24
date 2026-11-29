package erp

import (
	"context"
	"time"
)

// PaymentDetails is the public financial projection. Decimal amounts are strings
// and credentials, mobile numbers and browser payment links are absent by design.
type PaymentDetails struct {
	Provider   string         `json:"provider"`
	Status     string         `json:"status"`
	Amount     string         `json:"amount"`
	InvoiceRef *string        `json:"invoiceRef"`
	PaidAt     *time.Time     `json:"paidAt"`
	Refund     *PaymentRefund `json:"refund"`
}
type PaymentRefund struct {
	Amount string `json:"amount"`
	Status string `json:"status"`
}
type ShipmentPayment struct {
	ShipmentNumber string `json:"shipmentNumber"`
	PaymentDetails
}
type OrderPayment struct {
	PaymentDetails
	Shipments []ShipmentPayment `json:"shipments,omitempty"`
}
type PaymentQuery struct {
	OrganizationID int64
	Direction      string
	IDs            []int64
}
type PaymentReader interface {
	ReadPayments(context.Context, PaymentQuery) (map[int64]*OrderPayment, error)
}

func (s *Service) attachSalesPayments(ctx context.Context, orgID int64, rows []SalesRow) error {
	if s.ports.Payments == nil || len(rows) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ShipmentID)
	}
	payments, err := s.ports.Payments.ReadPayments(ctx, PaymentQuery{OrganizationID: orgID, Direction: "sales", IDs: ids})
	if err != nil {
		return NewError("ERP_INTERNAL", 500, nil)
	}
	for i := range rows {
		rows[i].Payment = payments[rows[i].ShipmentID]
	}
	return nil
}

func (s *Service) attachPurchasePayments(ctx context.Context, orgID int64, rows []PurchaseRow) error {
	if s.ports.Payments == nil || len(rows) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.OrderID)
	}
	payments, err := s.ports.Payments.ReadPayments(ctx, PaymentQuery{OrganizationID: orgID, Direction: "purchase", IDs: ids})
	if err != nil {
		return NewError("ERP_INTERNAL", 500, nil)
	}
	for i := range rows {
		rows[i].Payment = payments[rows[i].OrderID]
	}
	return nil
}

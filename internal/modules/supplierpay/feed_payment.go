package supplierpay

import (
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
	"time"
)

type FeedPaymentQuery struct {
	OrganizationID int64
	Direction      string
	IDs            []int64
}
type FeedPayment struct {
	OrderID, ShipmentID int64
	ShipmentNumber      string
	Status              InvoiceStatus
	Amount              money.Amount
	InvoiceRef          string
	PaidAt              *time.Time
	RefundAmount        *money.Amount
	RefundStatus        string
}

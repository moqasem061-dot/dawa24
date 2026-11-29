package supplierpay

import (
	"context"
	"github.com/jackc/pgx/v5"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
)

// InvoiceWork is restricted to buyer and worker reads; supplier views use Invoice.
type InvoiceWork struct {
	Invoice
	RedirectURL     string
	ReturnTokenHash []byte
	OrderNumber     string
	ShipmentNumber  string
	BuyerUserID     int64
}

type CreateFailure struct {
	Invoice     Invoice
	Code        string
	TimedOut    bool
	At          time.Time
	NextAttempt time.Time
}

type CreatedInvoice struct {
	Invoice Invoice
	Remote  stryve.CreateInvoiceResult
	At      time.Time
}

type InvoiceWorkRepository interface {
	ClaimCreate(context.Context, queue.SupplierPayCreateInvoiceArgs, time.Time) (*InvoiceWork, error)
	CreateFailed(context.Context, CreateFailure) error
	InvoiceCreated(context.Context, CreatedInvoice) (bool, error)
	ClaimCheck(context.Context, CheckRequest, time.Time) (*InvoiceWork, error)
	ApplyCheck(context.Context, CheckAnswer) (bool, error)
	DueChecks(context.Context, time.Time) ([]CheckRequest, error)
	OrderInvoiceStatuses(context.Context, pgx.Tx, Invoice) (map[int64]InvoiceStatus, error)
}

type OrderPaymentTarget struct{ OrderID, BuyerOrgID int64 }
type OrderPaymentChange struct {
	OrderPaymentTarget
	Status string
}
type OrderPayments interface {
	LockPaymentOrder(context.Context, pgx.Tx, OrderPaymentTarget) error
	ActiveShipmentIDs(context.Context, pgx.Tx, OrderPaymentTarget) ([]int64, error)
	AlternativeStatuses(context.Context, pgx.Tx, OrderPaymentTarget) (map[int64]InvoiceStatus, error)
	SetPaymentStatus(context.Context, pgx.Tx, OrderPaymentChange) error
}

type CheckRequest struct {
	InvoiceID, SupplierOrgID, ActorUserID int64
	Source                                string
}

type CheckAnswer struct {
	Request     CheckRequest
	Invoice     Invoice
	Paid        bool
	Code        string
	At          time.Time
	NextCheckAt *time.Time
}

type InvoiceRetry struct {
	After time.Duration
	Cause error
}

func (e *InvoiceRetry) Error() string { return "supplierpay: invoice retry scheduled" }
func (e *InvoiceRetry) Unwrap() error { return e.Cause }

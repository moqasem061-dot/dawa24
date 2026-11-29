package supplierpay

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// SwitchPaymentRequest identifies an owned invoice, never a caller-selected
// supplier or amount. WalletUserID is resolved from the buyer organization.
type SwitchPaymentRequest struct {
	PublicID                              string
	BuyerOrgID, ActorUserID, WalletUserID int64
	BoundBranchID                         *int64
	Method                                string
}

type AlternativePayments interface {
	ChangeShipmentPayment(context.Context, pgx.Tx, Invoice, SwitchPaymentRequest) error
}

type AlternativeRepository interface {
	SwitchPayment(context.Context, SwitchPaymentRequest, func(context.Context, pgx.Tx, Invoice) error) error
}

func (s *InvoiceService) SwitchPayment(ctx context.Context, in SwitchPaymentRequest) error {
	return s.AlternativeRepo.SwitchPayment(ctx, in, func(ctx context.Context, tx pgx.Tx, invoice Invoice) error {
		if err := s.Alternatives.ChangeShipmentPayment(ctx, tx, invoice, in); err != nil {
			return err
		}
		return s.SyncOrderPayment(ctx, tx, invoice)
	})
}

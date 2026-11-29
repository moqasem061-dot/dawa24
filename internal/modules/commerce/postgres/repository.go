package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"

	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// Repository implements commerce.Repository using PostgreSQL.
type Repository struct {
	db                *database.DB
	refunder          WalletOrderRefunder
	payer             WalletOrderPayer
	accepted          func(context.Context, pgx.Tx, int64, int64) error
	integratedPayment func(context.Context, pgx.Tx, int64, int64) error
	shipmentChanged   func(context.Context, pgx.Tx, commerce.ShipmentTransition) error
}

func (r *Repository) WithShipmentChangedHook(hook func(context.Context, pgx.Tx, commerce.ShipmentTransition) error) *Repository {
	r.shipmentChanged = hook
	return r
}

func (r *Repository) notifyShipmentChanged(ctx context.Context, tx pgx.Tx, in commerce.ShipmentTransition) error {
	if r.shipmentChanged != nil {
		return r.shipmentChanged(ctx, tx, in)
	}
	return nil
}

func (r *Repository) notifyOrderShipmentsChanged(ctx context.Context, tx pgx.Tx, in commerce.ShipmentTransition) error {
	if r.shipmentChanged == nil {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT id FROM commerce.order_shipments WHERE order_id=$1 ORDER BY id`, in.OrderID)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		in.ShipmentID = id
		if err := r.notifyShipmentChanged(ctx, tx, in); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) WithIntegratedPaymentSync(sync func(context.Context, pgx.Tx, int64, int64) error) *Repository {
	r.integratedPayment = sync
	return r
}

func (r *Repository) syncIntegratedPayment(ctx context.Context, tx pgx.Tx, order *commerce.Order) error {
	if order.PaymentMethod == "stryve" && order.OrganizationID != nil && r.integratedPayment != nil {
		return r.integratedPayment(ctx, tx, order.ID, *order.OrganizationID)
	}
	return nil
}

// WithShipmentAcceptedHook connects local transactional side effects without
// coupling commerce to the module that owns them.
func (r *Repository) WithShipmentAcceptedHook(hook func(context.Context, pgx.Tx, int64, int64) error) *Repository {
	r.accepted = hook
	return r
}

// NewRepository creates a new PostgreSQL commerce repository.
func NewRepository(db *database.DB) *Repository {
	return &Repository{db: db}
}

// WalletOrderRefunder credits a wallet from inside the commerce transaction, so
// that a cancellation and its refund commit together. The billing repository
// implements it; the composition root wires it with WithWalletRefunder. The
// commerce module never imports billing.
type WalletOrderRefunder interface {
	CreditOrderRefund(ctx context.Context, tx pgx.Tx, orderID int64, capAmount *money.Amount, key, description string, actorID int64) (money.Amount, error)
	OrderNetDebit(ctx context.Context, tx pgx.Tx, orderID int64) (money.Amount, error)
}

// WithWalletRefunder sets the refunder used for wallet-paid orders.
func (r *Repository) WithWalletRefunder(refunder WalletOrderRefunder) *Repository {
	r.refunder = refunder
	return r
}

// WalletOrderPayer debits a buyer's wallet for one supplier shipment, inside the
// commerce transaction that confirms the shipment. The billing repository
// implements it; the composition root wires it with WithWalletPayer.
type WalletOrderPayer interface {
	DebitOrderShipment(ctx context.Context, tx pgx.Tx, walletUserID, orderID, shipmentID int64, amount money.Amount, description string, actorUserID int64) error
}

// WithWalletPayer sets the payer used to charge wallet-paid shipments.
func (r *Repository) WithWalletPayer(payer WalletOrderPayer) *Repository {
	r.payer = payer
	return r
}

package supplierpayports

import (
	"context"

	"github.com/jackc/pgx/v5"

	billingpg "github.com/moqasem061-dot/dawa24/internal/modules/billing/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	commercepg "github.com/moqasem061-dot/dawa24/internal/modules/commerce/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

type Orders struct{ Commerce *commercepg.Repository }

func NewOrders(db *database.DB) Orders {
	billing := billingpg.NewRepository(db)
	return Orders{Commerce: commercepg.NewRepository(db).WithWalletPayer(billing).WithWalletRefunder(billing)}
}

type Alternatives struct {
	Orders  Orders
	Billing *billingpg.Repository
}

func (p Alternatives) ChangeShipmentPayment(ctx context.Context, tx pgx.Tx, invoice supplierpay.Invoice, in supplierpay.SwitchPaymentRequest) error {
	if err := p.Billing.RequireCheckoutAlternative(ctx, tx, in.Method); err != nil {
		return err
	}
	return p.Orders.Commerce.ChangeShipmentPayment(ctx, tx, commercepg.ShipmentPaymentChange{
		OrderID: invoice.OrderID, BuyerOrgID: invoice.BuyerOrgID, ShipmentID: invoice.ShipmentID, SupplierOrgID: invoice.SupplierOrgID,
		ActorUserID: in.ActorUserID, WalletUserID: in.WalletUserID, Method: in.Method})
}

func (p Orders) AlternativeStatuses(ctx context.Context, tx pgx.Tx, target supplierpay.OrderPaymentTarget) (map[int64]supplierpay.InvoiceStatus, error) {
	statuses, err := p.Commerce.AlternativePaymentStatuses(ctx, tx, target.OrderID, target.BuyerOrgID)
	if err != nil {
		return nil, err
	}
	mapped := make(map[int64]supplierpay.InvoiceStatus, len(statuses))
	for id, status := range statuses {
		switch status {
		case commerce.PaymentPaid:
			mapped[id] = supplierpay.StatusPaid
		case commerce.PaymentRefunded:
			mapped[id] = supplierpay.StatusRefunded
		case commerce.PaymentPartiallyRefunded:
			mapped[id] = supplierpay.StatusRefundDue
		default:
			mapped[id] = supplierpay.StatusNeedsConnection
		}
	}
	return mapped, nil
}

func (p Orders) LockPaymentOrder(ctx context.Context, tx pgx.Tx, target supplierpay.OrderPaymentTarget) error {
	return p.Commerce.LockIntegratedPaymentOrder(ctx, tx, target.OrderID, target.BuyerOrgID)
}

func (p Orders) ActiveShipmentIDs(ctx context.Context, tx pgx.Tx, target supplierpay.OrderPaymentTarget) ([]int64, error) {
	return p.Commerce.ActivePaymentShipmentIDs(ctx, tx, target.OrderID, target.BuyerOrgID)
}
func (p Orders) SetPaymentStatus(ctx context.Context, tx pgx.Tx, in supplierpay.OrderPaymentChange) error {
	return p.Commerce.SetIntegratedPaymentStatus(ctx, tx, commercepg.IntegratedPaymentStatus{OrderID: in.OrderID, BuyerOrgID: in.BuyerOrgID, Status: commerce.PaymentStatus(in.Status)})
}

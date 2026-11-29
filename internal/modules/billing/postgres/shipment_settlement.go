package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

type ShipmentSettlement struct {
	OrderID, IssuerOrgID, BuyerOrgID, ActorUserID int64
	InvoiceTotal, Paid                            money.Amount
}

func (r *Repository) WithShipmentSettlement(settle func(context.Context, pgx.Tx, ShipmentSettlement) error) *Repository {
	r.shipmentSettlement = settle
	return r
}

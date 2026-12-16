package postgres

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
)

const orderLineQuantityBoundsProjection = `
	CASE
	    WHEN o.offer_id IS NOT NULL AND l.product_id IS NULL AND l.product_variant_id IS NULL THEN 1
	    ELSE GREATEST(COALESCE(pv.min_order_qty, 1), COALESCE(NULLIF(op.custom_qty, 0), 1))
	END as min_order_qty,
	CASE
	    WHEN o.offer_id IS NOT NULL AND l.product_id IS NULL AND l.product_variant_id IS NULL THEN 1
	    ELSE COALESCE(op.max_qty_per_order, 0)
	END as max_qty_per_order`

// PERF OPTIMIZATION NOTE (Priority 10):
// hydrateOrderDetails executes 3 queries per order (customer org/branch, shipments, order lines).
// When invoked in loops (e.g. ListVendorNegotiationOrdersWithTotal for 25 orders), this triggers
// an N+1 query pattern (1 + 25x3 = 76 queries).
// Future refactor: bulk-hydrate using WHERE order_id = ANY($1) in 3 batch queries for all orders,
// then map back to orders in Go memory.
func hydrateOrderDetails(txCtx context.Context, tx pgx.Tx, o *commerce.Order) error {
	if o == nil {
		return nil
	}

	// 1. Hydrate customer branch & organization info
	queryCustomer := `
		SELECT COALESCE(org.name, '{"ar":"","en":""}'::jsonb),
		       COALESCE(b.name, '{"ar":"","en":""}'::jsonb),
		       COALESCE(b.address, ''),
		       COALESCE(b.phone, ''),
		       COALESCE(b.manager_name, '')
		FROM commerce.orders ord
		LEFT JOIN org.organizations org ON org.id = ord.organization_id
		LEFT JOIN org.branches b ON b.id = ord.branch_id
		WHERE ord.id = $1;
	`
	_ = database.Soft(txCtx, tx, func() error {
		return tx.QueryRow(txCtx, queryCustomer, o.ID).Scan(
			&o.CustomerOrgName,
			&o.CustomerBranchName,
			&o.CustomerBranchAddress,
			&o.CustomerBranchPhone,
			&o.CustomerManagerName,
		)
	})

	// 2. Load shipments
	queryShipments := `
		SELECT s.id, s.public_id, s.order_id, s.organization_id, s.branch_id, s.shipment_number,
		       s.status, s.subtotal, s.shipping_fee, s.total_amount, s.tracking_number,
		       s.carrier_name, s.delivery_code, s.delivery_attempts, s.delivery_locked_until,
		       s.delivery_notes, s.collected_amount_minor, s.delivered_by_courier_at,
		       s.shipped_at, s.delivered_at, s.created_at, s.updated_at,
		       COALESCE(org.name, '{"ar":"مورد معتمد","en":"Approved Supplier"}'::jsonb) AS vendor_name,
		       s.delivery_pin_required,s.payment_method_override,s.manual_paid_at,s.wallet_paid_amount,s.wallet_paid_at,s.wallet_refunded_amount
		FROM commerce.order_shipments s
		LEFT JOIN org.organizations org ON org.id = s.organization_id
		WHERE s.order_id = $1
		ORDER BY s.id ASC;
	`
	sRows, err := tx.Query(txCtx, queryShipments, o.ID)
	if err == nil {
		defer sRows.Close()
		shipmentMap := make(map[int64]*commerce.OrderShipment)
		for sRows.Next() {
			var s commerce.OrderShipment
			var statusStr string
			if err := sRows.Scan(
				&s.ID, &s.PublicID, &s.OrderID, &s.OrganizationID, &s.BranchID,
				&s.ShipmentNumber, &statusStr, &s.Subtotal, &s.ShippingFee,
				&s.TotalAmount, &s.TrackingNumber, &s.CarrierName,
				&s.DeliveryCode, &s.DeliveryAttempts, &s.DeliveryLockedUntil,
				&s.DeliveryNotes, &s.CollectedAmountMinor, &s.DeliveredByCourierAt,
				&s.ShippedAt, &s.DeliveredAt, &s.CreatedAt, &s.UpdatedAt,
				&s.VendorName, &s.DeliveryPINRequired,
				&s.PaymentMethodOverride, &s.ManualPaidAt, &s.WalletPaidAmount, &s.WalletPaidAt, &s.WalletRefundedAmount,
			); err == nil {
				s.Status = commerce.OrderStatus(statusStr)
				s.OrderNumber = o.OrderNumber
				s.CustomerOrgName = o.CustomerOrgName
				s.CustomerBranchName = o.CustomerBranchName
				s.CustomerBranchAddress = o.CustomerBranchAddress
				s.CustomerBranchPhone = o.CustomerBranchPhone
				s.CustomerManagerName = o.CustomerManagerName
				s.PaymentMethod = s.EffectivePaymentMethod(o.PaymentMethod)
				s.PaymentStatus = o.PaymentStatus
				s.Notes = o.Notes
				s.IsNegotiation = o.IsNegotiation
				s.NegotiationStatus = o.NegotiationStatus
				s.NegotiationNotes = o.NegotiationNotes

				o.Shipments = append(o.Shipments, &s)
				shipmentMap[s.ID] = &s
			}
		}

		// 3. Load order lines with real-time stock & constraint metadata
		var orgIDParam int64
		if o.OrganizationID != nil {
			orgIDParam = *o.OrganizationID
		}

		queryLines := `
			SELECT l.id, l.order_id, l.shipment_id, l.organization_id, l.product_id,
			       l.product_variant_id, l.product_name, l.variant_name, l.sku,
			       l.offer_product_id, l.unit_price, l.quantity, l.discount_amount,
			       l.total_price, l.cost_price, COALESCE(l.cost_discount_percentage, 0.00),
			       l.list_price, l.original_price, l.original_discount,
			       l.is_negotiated, COALESCE(l.proposed_unit_price, 0) as proposed_unit_price, l.rating,
			       COALESCE(stk.available_stock, 0) as available_stock,
			       ` + orderLineQuantityBoundsProjection + `
			FROM commerce.order_lines l
			JOIN commerce.orders o ON o.id = l.order_id
			LEFT JOIN catalog.product_variants pv ON pv.id = l.product_variant_id AND pv.deleted_at IS NULL
			LEFT JOIN promo.offer_products op ON op.id = l.offer_product_id
			LEFT JOIN LATERAL (
			    SELECT COALESCE(SUM(s.quantity), 0)::int AS available_stock
			    FROM inventory.stocks s
			    WHERE s.product_variant_id = l.product_variant_id
			      AND (s.organization_id = l.organization_id OR ($2::bigint > 0 AND s.organization_id = $2))
			      AND s.deleted_at IS NULL
			) stk ON true
			WHERE l.order_id = $1
			ORDER BY l.id ASC;
		`
		lRows, err := tx.Query(txCtx, queryLines, o.ID, orgIDParam)
		if err == nil {
			defer lRows.Close()
			for lRows.Next() {
				var l commerce.OrderLine
				if err := lRows.Scan(
					&l.ID, &l.OrderID, &l.ShipmentID, &l.OrganizationID, &l.ProductID,
					&l.ProductVariantID, &l.ProductName, &l.VariantName, &l.SKU,
					&l.OfferProductID, &l.UnitPrice, &l.Quantity, &l.DiscountAmount,
					&l.TotalPrice, &l.CostPrice, &l.CostDiscountPercentage,
					&l.ListPrice, &l.OriginalPrice, &l.OriginalDiscount,
					&l.IsNegotiated, &l.ProposedUnitPrice, &l.Rating,
					&l.AvailableStock, &l.MinOrderQty, &l.MaxQtyPerOrder,
				); err == nil {
					o.Lines = append(o.Lines, &l)
					if sh, ok := shipmentMap[l.ShipmentID]; ok {
						sh.Lines = append(sh.Lines, &l)
					}
				}
			}
		}
	}
	return nil
}

// GetOrderByID retrieves order details.
func (r *Repository) GetOrderByID(ctx context.Context, id int64) (*commerce.Order, error) {
	var o *commerce.Order
	err := r.db.InReadTx(database.AsSystem(ctx), func(txCtx context.Context, tx pgx.Tx) error {
		query := `
			SELECT ` + orderColumns + `
			FROM commerce.orders
			WHERE id = $1 AND deleted_at IS NULL;
		`
		var err error
		o, err = scanOrder(tx.QueryRow(txCtx, query, id))
		if err != nil {
			if database.IsNotFound(err) {
				return apperr.NotFound("order")
			}
			return err
		}
		return hydrateOrderDetails(txCtx, tx, o)
	})
	if err != nil {
		return nil, err
	}
	return o, nil
}

// GetOrderByNumber retrieves an order by its public business identifier.
func (r *Repository) GetOrderByNumber(ctx context.Context, number string) (*commerce.Order, error) {
	var o *commerce.Order
	err := r.db.InReadTx(database.AsSystem(ctx), func(txCtx context.Context, tx pgx.Tx) error {
		query := `
			SELECT ` + orderColumns + `
			FROM commerce.orders
			WHERE order_number = $1 AND deleted_at IS NULL;
		`
		var err error
		o, err = scanOrder(tx.QueryRow(txCtx, query, number))
		if err != nil {
			if database.IsNotFound(err) {
				return apperr.NotFound("order")
			}
			return err
		}
		return hydrateOrderDetails(txCtx, tx, o)
	})
	if err != nil {
		return nil, err
	}
	return o, nil
}

// UpdateOrderStatus transitions order status and records an entry in the audit history.
func (r *Repository) UpdateOrderStatus(
	ctx context.Context,
	orderID int64,
	toStatus commerce.OrderStatus,
	history commerce.OrderStatusHistory,
) error {
	return r.db.InTx(database.AsSystem(ctx), func(txCtx context.Context, tx pgx.Tx) error {
		locked, err := lockAPICancellationOrder(txCtx, tx, orderID)
		if err != nil {
			return err
		}
		currentStatus := string(locked.Status)
		customerOrgID := locked.OrganizationID
		if toStatus == commerce.StatusCancelled {
			if err := commerce.CheckCancellation(locked); err != nil {
				return err
			}
		}

		if !commerce.IsValidStatusTransition(commerce.OrderStatus(currentStatus), toStatus) {
			return apperr.Validation("order.invalid_transition", fmt.Sprintf("Cannot transition order from %s to %s", currentStatus, toStatus), nil)
		}

		queryUpdate := `UPDATE commerce.orders SET status = $2, updated_at = now() WHERE id = $1;`
		if _, err := tx.Exec(txCtx, queryUpdate, orderID, string(toStatus)); err != nil {
			return err
		}

		if toStatus == commerce.StatusCancelled {
			// A hard error (audit L7): an order marked cancelled while its open
			// shipments stay live would be refunded below and still be fulfilled.
			if _, err := tx.Exec(txCtx, `
				UPDATE commerce.order_shipments
				SET status = 'cancelled', updated_at = now()
				WHERE order_id = $1 AND status NOT IN ('delivered', 'completed', 'shipped', 'in_transit', 'out_for_delivery');
			`, orderID); err != nil {
				return fmt.Errorf("commerce postgres: cancel order shipments: %w", err)
			}
		}

		queryHistory := `
			INSERT INTO commerce.order_status_history (
				order_id, shipment_id, from_status, to_status, notes, changed_by_user_id
			) VALUES ($1, $2, $3, $4, $5, $6);
		`
		_, err = tx.Exec(txCtx, queryHistory,
			orderID, history.ShipmentID, currentStatus, string(toStatus), history.Notes, history.ChangedByUserID,
		)
		if err != nil {
			return err
		}

		auditAction := "order." + string(toStatus)
		if toStatus == commerce.StatusRefunded {
			auditAction = "commerce.refund"
		}
		var actorID int64
		if history.ChangedByUserID != nil {
			actorID = *history.ChangedByUserID
		}

		// 1. Audit log for Customer/Pharmacy org
		if customerOrgID != nil && *customerOrgID > 0 {
			_ = database.WriteAudit(txCtx, tx, database.AuditEntry{
				OrganizationID: customerOrgID,
				ActorUserID:    actorID,
				Action:         auditAction,
				EntityType:     "order",
				EntityID:       strconv.FormatInt(orderID, 10),
				Before:         map[string]any{"status": currentStatus},
				After:          map[string]any{"status": string(toStatus), "notes": history.Notes},
			})
		}

		// 2. Audit log for Vendor org(s)
		var vendorOrgIDs []int64
		if history.ShipmentID != nil && *history.ShipmentID > 0 {
			var vOrgID int64
			if err := tx.QueryRow(txCtx, `SELECT organization_id FROM commerce.order_shipments WHERE id = $1`, *history.ShipmentID).Scan(&vOrgID); err == nil && vOrgID > 0 {
				vendorOrgIDs = append(vendorOrgIDs, vOrgID)
			}
		} else {
			rows, err := tx.Query(txCtx, `SELECT DISTINCT organization_id FROM commerce.order_shipments WHERE order_id = $1`, orderID)
			if err == nil {
				defer rows.Close()
				for rows.Next() {
					var vOrgID int64
					if err := rows.Scan(&vOrgID); err == nil && vOrgID > 0 {
						vendorOrgIDs = append(vendorOrgIDs, vOrgID)
					}
				}
			}
		}

		for _, vOrgID := range vendorOrgIDs {
			orgIDVal := vOrgID
			_ = database.WriteAudit(txCtx, tx, database.AuditEntry{
				OrganizationID: &orgIDVal,
				ActorUserID:    actorID,
				Action:         auditAction,
				EntityType:     "order",
				EntityID:       strconv.FormatInt(orderID, 10),
				Before:         map[string]any{"status": currentStatus},
				After:          map[string]any{"status": string(toStatus), "notes": history.Notes},
			})
		}

		if err := r.notifyOrderShipmentsChanged(txCtx, tx, commerce.ShipmentTransition{OrderID: orderID, ActorUserID: actorID, Status: toStatus}); err != nil {
			return err
		}
		switch toStatus {
		case commerce.StatusCancelled:
			_, err = r.refundWalletDebits(txCtx, tx, locked, nil, orderCancelKey(orderID), actorID, history.Notes)
			return err
		case commerce.StatusRefunded:
			credited, err := r.refundWalletDebits(txCtx, tx, locked, nil, orderRefundKey(orderID), actorID, history.Notes)
			if err != nil {
				return err
			}
			// An order that is already refunded stays refunded, with no money moved.
			if commerce.IsWalletPayment(locked.PaymentMethod) && !credited.IsPositive() && currentStatus != string(commerce.StatusRefunded) {
				return apperr.Conflict("order.refund_nothing_to_refund",
					"لا توجد مدفوعات من المحفظة لاسترجاعها لهذا الطلب. There is no wallet payment to refund for this order.")
			}
			return nil
		}
		return nil
	})
}

// UpdateOrderPaymentStatus modifies the payment status of an order.
func (r *Repository) UpdateOrderPaymentStatus(ctx context.Context, orderID int64, paymentStatus commerce.PaymentStatus) error {
	return r.db.InTx(database.AsSystem(ctx), func(txCtx context.Context, tx pgx.Tx) error {
		query := `UPDATE commerce.orders SET payment_status = $2, updated_at = now() WHERE id = $1;`
		res, err := tx.Exec(txCtx, query, orderID, string(paymentStatus))
		if err != nil {
			return fmt.Errorf("commerce postgres: update payment status: %w", err)
		}
		if res.RowsAffected() == 0 {
			return apperr.NotFound("order")
		}
		return nil
	})
}

// ListOrdersByCustomer retrieves customer orders.
func (r *Repository) ListOrdersByCustomer(ctx context.Context, customerID int64, limit, offset int) ([]*commerce.Order, error) {
	orders, _, err := r.ListOrdersByCustomerWithTotal(ctx, customerID, limit, offset)
	return orders, err
}

// ListOrdersByCustomerWithTotal retrieves paginated customer orders along with the total count.
func (r *Repository) ListOrdersByCustomerWithTotal(ctx context.Context, customerID int64, limit, offset int) ([]*commerce.Order, int, error) {
	var orders []*commerce.Order
	var total int
	err := r.db.InReadTx(database.AsSystem(ctx), func(txCtx context.Context, tx pgx.Tx) error {
		countSQL := `
			SELECT count(*)
			FROM commerce.orders
			WHERE customer_id = $1 AND deleted_at IS NULL;
		`
		if err := tx.QueryRow(txCtx, countSQL, customerID).Scan(&total); err != nil {
			return err
		}

		if limit <= 0 || limit > 100 {
			limit = 25
		}
		if offset < 0 {
			offset = 0
		}

		query := `
			SELECT ` + orderColumns + `
			FROM commerce.orders
			WHERE customer_id = $1 AND deleted_at IS NULL
			ORDER BY created_at DESC, id DESC
			LIMIT $2 OFFSET $3;
		`
		rows, err := tx.Query(txCtx, query, customerID, limit, offset)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			o, err := scanOrder(rows)
			if err != nil {
				return err
			}
			orders = append(orders, o)
		}
		return rows.Err()
	})
	return orders, total, err
}

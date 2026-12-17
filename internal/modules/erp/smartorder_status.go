package erp

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Reading back a smart order.
//
// POST /smart-orders answers as soon as the order is queued; matching and
// placing take seconds to minutes. GET /smart-orders/{smartOrderId} is how the
// ERP learns what happened: whether an order was placed, and for each line
// whether it was ordered or left out and why, so the pharmacist can see what
// still needs ordering.

// Smart-order states reported to the ERP.
const (
	SmartOrderStateProcessing       = "processing"
	SmartOrderStateOrdered          = "ordered"
	SmartOrderStatePartiallyOrdered = "partially_ordered"
	SmartOrderStateNotOrdered       = "not_ordered"
	SmartOrderStateNeedsReview      = "needs_review"
	SmartOrderStateFailed           = "failed"
)

// SmartOrderStatus is one smart order as the ERP sees it.
type SmartOrderStatus struct {
	SmartOrderID string                 `json:"smartOrderId"`
	RunNumber    string                 `json:"runNumber"`
	State        string                 `json:"state"`
	Step         int                    `json:"step"`
	OrderID      *int64                 `json:"orderId"`
	ItemCount    int                    `json:"itemCount"`
	OrderedCount int                    `json:"orderedCount"`
	SkippedCount int                    `json:"skippedCount"`
	EstimatedNet *string                `json:"estimatedTotal"`
	Message      *string                `json:"message"`
	CreatedAt    time.Time              `json:"createdAt"`
	FinalizedAt  *time.Time             `json:"finalizedAt"`
	Items        []SmartOrderStatusItem `json:"items"`
}

// SmartOrderStatusItem is one line: what was sent, what it matched, and
// whether it was ordered. Status is "ordered", "skipped" or "pending" (the run
// is still working). Reason names why a line was skipped.
type SmartOrderStatusItem struct {
	Row                int      `json:"row"`
	ProductName        string   `json:"productName"`
	SKU                string   `json:"sku"`
	Barcode            string   `json:"barcode"`
	Quantity           float64  `json:"quantity"`
	Status             string   `json:"status"`
	Reason             *string  `json:"reason"`
	MatchedProductID   *int64   `json:"dawa24ProductId"`
	MatchedProductName *string  `json:"dawa24ProductName"`
	MatchBasis         *string  `json:"matchBasis"`
	MatchConfidence    *float64 `json:"matchConfidence"`
	SupplierOrgID      *int64   `json:"supplierId"`
	UnitNetPrice       *string  `json:"unitNetPrice"`
}

// SmartOrderStatusReader reads one smart order of the buyer organization. It
// returns ErrSmartOrderNotFound when the organization has no such run.
type SmartOrderStatusReader interface {
	SmartOrderStatus(ctx context.Context, orgID int64, smartOrderID string) (SmartOrderStatus, error)
}

// ErrSmartOrderNotFound is the reader's answer for an unknown id.
var ErrSmartOrderNotFound = errors.New("smart order not found")

// maxSmartOrderID bounds the path segment before any lookup.
const maxSmartOrderID = 64

// GetSmartOrder returns one smart order of the key's organization.
func (s *Service) GetSmartOrder(ctx context.Context, p Principal, smartOrderID string) (SmartOrderStatus, error) {
	if err := requireScope(p, ScopeSmartOrderWrite); err != nil {
		return SmartOrderStatus{}, err
	}
	smartOrderID = strings.TrimSpace(smartOrderID)
	if smartOrderID == "" || len(smartOrderID) > maxSmartOrderID {
		return SmartOrderStatus{}, NewError("ERP_VALIDATION", 422, map[string]any{"fields": []string{"smartOrderId"}})
	}
	reader, ok := s.ports.SmartOrders.(SmartOrderStatusReader)
	if !ok || s.ports.SmartOrders == nil {
		return SmartOrderStatus{}, NewError("ERP_UNAVAILABLE", 503, nil)
	}
	st, err := reader.SmartOrderStatus(ctx, p.OrganizationID, smartOrderID)
	if errors.Is(err, ErrSmartOrderNotFound) {
		return SmartOrderStatus{}, NewError("ERP_NOT_FOUND", 404, nil)
	}
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			return SmartOrderStatus{}, e
		}
		return SmartOrderStatus{}, NewError("ERP_INTERNAL", 500, nil)
	}
	if st.Items == nil {
		st.Items = []SmartOrderStatusItem{}
	}
	return st, nil
}

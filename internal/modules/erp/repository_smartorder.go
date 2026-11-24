package erp

import (
	"context"
	"time"
)

// SmartOrderRepository is the idempotency record of smart-order drafts. It is the
// purchase record under its own scope ('smart_order'), so one reference can name
// both a purchase order and a smart order without colliding.
type SmartOrderRepository interface {
	// BeginSmartOrder inserts the in_progress row, or reads the row that exists.
	BeginSmartOrder(ctx context.Context, orgID, integrationID int64, ref, requestSHA string) (IdemState, error)
	// FinishSmartOrder stores the response (and the run number) and writes the
	// audit row in one transaction.
	FinishSmartOrder(ctx context.Context, orgID, integrationID int64, ref, runNumber string, response []byte, audit AuditRecord) error
	// DeleteSmartOrder frees an in_progress reference after a refusal.
	DeleteSmartOrder(ctx context.Context, orgID, integrationID int64, ref string) error
}

// SmartOrderItem is one requested product. At least one of ProductName, Barcode
// and SKU is set; Quantity is a whole number from 1 to maxSmartOrderQuantity.
type SmartOrderItem struct {
	ProductName string `json:"productName,omitempty"`
	Barcode     string `json:"barcode,omitempty"`
	SKU         string `json:"sku,omitempty"`
	Quantity    int    `json:"quantity"`
}

// CreateSmartOrderRequest is the body of POST /smart-orders after decoding.
type CreateSmartOrderRequest struct {
	Reference string           `json:"reference"`
	Name      string           `json:"name,omitempty"`
	Items     []SmartOrderItem `json:"items"`
}

// SmartOrderRow is the answer of POST /smart-orders. It is also what the
// idempotency record stores, so a replay returns the same body.
type SmartOrderRow struct {
	SmartOrderID string    `json:"smartOrderId"`
	RunNumber    string    `json:"runNumber"`
	State        string    `json:"state"`
	Step         int       `json:"step"`
	ItemCount    int       `json:"itemCount"`
	ContinueURL  string    `json:"continueUrl"`
	CreatedAt    time.Time `json:"createdAt"`
}

// SmartOrderResult is the draft the call answers with. Replay is true when the
// reference was seen before and the stored draft is returned.
type SmartOrderResult struct {
	Replay bool
	Row    SmartOrderRow
}

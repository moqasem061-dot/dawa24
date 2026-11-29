package erp

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/moqasem061-dot/dawa24/internal/shared/money"
	"github.com/moqasem061-dot/dawa24/internal/shared/productmatch"
)

// Ports are the module-boundary adaptations (plan traps 10, 18): the erp
// module never imports a sibling module. The composition root (cmd/server,
// cmd/worker through internal/composition/erpports) fills them; a nil port
// means the slice that needs it is not wired on this binary.
type Ports struct {
	VariantWriter VariantWriter
	StockWriter   StockWriter
	Matcher       Matcher
	MatchMemory   MatchMemory
	Enqueuer      Enqueuer
	Decider       OrderDecider
	Placer        PurchasePlacer
	SmartOrders   SmartOrderDrafter
	Payments      PaymentReader
}

// OrderDecider confirms or rejects one supplier shipment through the website's
// decision rules. The adapter lives in cmd/server; erp sees only this port.
type OrderDecider interface {
	Decide(ctx context.Context, d ShipmentDecision) (ShipmentDecisionResult, error)
}

// ShipmentDecision is one confirm or reject for a supplier shipment. Status is
// "confirmed" or "rejected"; Reason is optional buyer-facing text. Audit is the
// record of the decision; the decider writes it through AuditTxHook inside the
// same transaction as the change (trap 15).
type ShipmentDecision struct {
	ShipmentID, OrganizationID int64
	Status                     string
	Reason                     string
	Audit                      AuditRecord
}

// ShipmentDecisionResult is what the decider reports: "confirmed", "rejected",
// "already_confirmed" or "already_rejected", and the shipment's status afterwards.
type ShipmentDecisionResult struct {
	Result      string
	OrderStatus string
}

// VariantWriter writes the catalog side of a synced chunk. Write inserts
// (VariantID 0) and updates in one call, mirroring
// catalog.Service.BulkWriteVariants; SetQuotaLimits mirrors
// catalog.Service.SetVariantQuotaLimits.
type VariantWriter interface {
	Write(ctx context.Context, orgID int64, rows []VariantWrite) (VariantWriteResult, error)
	SetQuotaLimits(ctx context.Context, orgID int64, limits map[int64]*int) error
}

// StockWriter replaces warehouse balances, mirroring
// inventory.Service.BulkWriteStocks(StockReplace). The failure map is keyed by
// the caller's Ref.
type StockWriter interface {
	Replace(ctx context.Context, rows []StockWrite) (map[int]string, error)
}

// Matcher is the deterministic matcher seam. It has exactly one method —
// Prepare — so the ERP can run with the Gateway down (trap 18). TestSyncNeverCallsEnhancement
// proves the shape at compile time.
type Matcher interface {
	Prepare(ctx context.Context, req productmatch.PrepareRequest) (productmatch.PrepareResult, error)
}

// MatchMemory stores confirmed associations in match_knowledge (trap 17:
// catalog.match_knowledge, Kind "supplier_code" from the sync and
// "human_confirm" from supplier review).
type MatchMemory interface {
	Remember(ctx context.Context, sc productmatch.Scope, k KnowledgeWrite) error
}

// Enqueuer inserts River jobs inside the acceptance transaction; satisfied by
// queue.Client.EnqueueTx through a lazy wrapper (trap 20).
type Enqueuer interface {
	EnqueueTx(ctx context.Context, tx pgx.Tx, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error)
}

// VariantWrite carries one chunk row to the catalog writer. VariantID 0 means
// insert (the adapter sets the catalog status active); otherwise update. The
// fields mirror catalog.ProductVariant.
type VariantWrite struct {
	Ref         int
	VariantID   int64
	ProductID   int64
	BranchID    int64
	Name        map[string]string
	SKU         string
	Barcode     string
	Unit        string
	BatchNumber string
	Price       money.Amount
	Discount    money.Amount
	ExpiryDate  *time.Time
}

// VariantWriteResult mirrors catalog.VariantWriteResult, Failures keyed by Ref.
type VariantWriteResult struct {
	Inserted     int
	Updated      int
	Failures     map[int]string
	IDs          map[int]int64
	InsertedRefs map[int]bool
}

// StockWrite carries one warehouse balance to the stock writer, mirroring
// inventory.StockWriteRow and its Stock.
type StockWrite struct {
	Ref            int
	OrganizationID int64
	WarehouseID    int64
	ProductID      int64
	VariantID      int64
	Quantity       int
	HasQuantity    bool
}

// KnowledgeWrite mirrors matching.KnowledgeWrite field by field
// (internal/modules/catalog/matching/domain.go:104) so the adapter converts
// without logic.
type KnowledgeWrite struct {
	SourceNamespace   string
	QuestionSignature string
	Kind              string
	TargetProductID   *int64
	TargetGranularity string
	PolicyVersion     string
	NormalizerVersion string
	DisplayText       string
}

// PurchasePlacer places one purchase order through the website's checkout rules
// (plan.md S7 step 5). The adapter lives in cmd/server; erp sees only this port.
// It quotes the lines, compares any sent price, and returns ERP_PO_PRICE_MISMATCH,
// ERP_PO_PAYMENT_NOT_SUPPORTED or ERP_PO_REFUSED as *Error values.
type PurchasePlacer interface {
	Place(ctx context.Context, p PurchaseRequest) (PlacedOrder, error)
}

// PurchaseRequest is one order to place for the buyer. BranchID is the key's
// receiving branch; BuyerOrgType is the buyer's organization type.
type PurchaseRequest struct {
	BuyerOrgID, BuyingUserID, BranchID int64
	BuyerOrgType                       string
	Lines                              []PurchaseLine
	Notes                              string
}

// PlacedOrder is the order the placer wrote.
type PlacedOrder struct {
	OrderID     int64
	OrderNumber string
	Total       money.Amount
}

// SmartOrderDrafter parks one smart-order run at the column-mapping step for the
// buyer. The adapter lives in cmd/server; erp sees only this port. It refuses
// with *Error values: ERP_SMART_ORDER_NOT_ALLOWED when the branch or the
// organization may not run smart orders, ERP_UNAVAILABLE when it is not wired.
type SmartOrderDrafter interface {
	Draft(ctx context.Context, req SmartOrderDraftRequest) (SmartOrderDraft, error)
}

// SmartOrderDraftRequest is one draft to create. UserID and BranchID are the key's
// buying user and receiving branch.
type SmartOrderDraftRequest struct {
	OrganizationID, UserID, BranchID int64
	Name                             string
	Items                            []SmartOrderItem
}

// SmartOrderDraft is the run the drafter wrote: its public id, run number,
// state ("draft"), wizard step (2) and creation time.
type SmartOrderDraft struct {
	PublicID  string
	RunNumber string
	State     string
	Step      int
	CreatedAt time.Time
}

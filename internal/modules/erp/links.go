package erp

import (
	"context"
	"strings"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// LinkFilter pages a supplier's product links. AfterID is the keyset
// (erp.product_links.id); Code, when set, keeps the one link of that external
// code; Limit is already capped by the caller.
type LinkFilter struct {
	AfterID int64
	Code    string
	Limit   int
}

// LinkedOffer is one code of the supplier's ERP linked to Dawa24: the link
// itself, the supplier's own offer (its variant, price, stock) and the product
// the offer belongs to, which usually sits in the master catalog.
type LinkedOffer struct {
	ID           int64
	ExternalCode string
	LinkSource   string
	TaxPercent   *money.Amount
	LinkedAt     time.Time
	LastSyncedAt *time.Time

	// The supplier's offer (catalog.product_variants, its own row).
	VariantID   int64
	ProductID   *int64
	OfferName   []byte // JSON {ar,en}
	SKU         string
	Barcode     string
	Unit        string
	BatchNumber string
	Price       money.Amount
	Discount    money.Amount
	Stock       int64
	ExpiryDate  *time.Time
	MinOrderQty int
	QuotaLimit  *int
	Status      string
	Deleted     bool
	UpdatedAt   time.Time

	// The linked product (JSON {ar,en} name and details); nil when the offer
	// has no readable product.
	ProductName []byte
	Product     *LinkedProduct
}

// Active reports whether pharmacies can see the offer: live and not deleted.
func (o LinkedOffer) Active() bool { return o.Status == "active" && !o.Deleted }

// LinkRepository reads the supplier's product links.
type LinkRepository interface {
	ListProductLinks(ctx context.Context, orgID, integrationID int64, f LinkFilter) ([]LinkedOffer, error)
}

// maxLinkCode is the longest external code a link can hold (the column check).
const maxLinkCode = 64

// ListProductLinks pages the codes of the key's ERP that are linked to Dawa24,
// with the supplier's offer and the linked product's details. Suppliers only,
// scope erp.products.sync; the organization and integration come from the key.
func (s *Service) ListProductLinks(ctx context.Context, p Principal, f LinkFilter) ([]LinkedOffer, error) {
	if err := requireScope(p, ScopeProductsSync); err != nil {
		return nil, err
	}
	if err := requireVendor(p); err != nil {
		return nil, err
	}
	f.Code = strings.TrimSpace(f.Code)
	if len(f.Code) > maxLinkCode {
		return nil, NewError("ERP_VALIDATION", 422, map[string]any{"fields": []string{"code"}})
	}
	if f.Limit < 1 {
		f.Limit = SyncItemsPageDefault
	}
	if f.Limit > SyncItemsPageMax {
		f.Limit = SyncItemsPageMax
	}
	rows, err := s.repo.ListProductLinks(ctx, p.OrganizationID, p.IntegrationID, f)
	if err != nil {
		return nil, NewError("ERP_INTERNAL", 500, nil)
	}
	return rows, nil
}

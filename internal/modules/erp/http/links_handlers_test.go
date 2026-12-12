package http

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	"github.com/moqasem061-dot/dawa24/internal/modules/erp/provider"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// linksHandlerRepo serves the key lookup from orderHandlerRepo and a fixed set
// of product links, recording the filter it was asked for.
type linksHandlerRepo struct {
	*orderHandlerRepo
	links   []erp.LinkedOffer
	gotOrg  int64
	gotInt  int64
	gotFilt erp.LinkFilter
}

func (r *linksHandlerRepo) ListProductLinks(_ context.Context, orgID, integrationID int64, f erp.LinkFilter) ([]erp.LinkedOffer, error) {
	r.gotOrg, r.gotInt, r.gotFilt = orgID, integrationID, f
	if len(r.links) > f.Limit {
		return r.links[:f.Limit], nil
	}
	return r.links, nil
}

func newLinksFixture(t *testing.T, scopes ...string) (*orderFixture, *linksHandlerRepo) {
	t.Helper()
	if len(scopes) == 0 {
		scopes = []string{erp.ScopeProductsSync}
	}
	pepper := []byte("links-handler-pepper-32-bytes-xx")
	full, prefix, hash, err := erp.GenerateKey("test", pepper)
	if err != nil {
		t.Fatal(err)
	}
	base := &orderHandlerRepo{keys: map[string]erp.KeyAuthRow{prefix: {
		APIKey: erp.APIKey{ID: 1, OrganizationID: 7, IntegrationID: 3, KeyPrefix: prefix, Status: "active",
			Scopes: scopes, WarehouseID: 40, BranchID: 41, RateLimitPerMinute: 600, MaxBatchItems: 50000},
		KeyHash: hash, IntegrationStatus: "active", Provider: provider.DefaultProvider,
	}}}
	repo := &linksHandlerRepo{orderHandlerRepo: base}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := erp.NewService(repo, erp.Ports{}, erp.Config{Pepper: pepper, Tag: "test", DefaultRate: 600, MaxBatchItems: 50000, Provider: provider.DefaultProvider}, logger)
	return &orderFixture{t: t, repo: base, routes: NewHandler(svc, erp.Config{}, nil, logger).Routes(), key: full}, repo
}

func fullLink() erp.LinkedOffer {
	tax := money.MustParse("14.00")
	productID := int64(5501)
	quota := 20
	expiry := time.Date(2027, 9, 30, 0, 0, 0, 0, time.UTC)
	synced := time.Date(2026, 12, 9, 10, 15, 0, 0, time.UTC)
	return erp.LinkedOffer{
		ID: 12, ExternalCode: "100245", LinkSource: "engine", TaxPercent: &tax,
		LinkedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), LastSyncedAt: &synced,
		VariantID: 91530, ProductID: &productID,
		OfferName: []byte(`{"ar":"بانادول اكسترا 24 قرص","en":"بانادول اكسترا 24 قرص"}`),
		SKU:       "100245", Barcode: "6221024000123", Unit: "علبة", BatchNumber: "B-77",
		Price: money.MustParse("62.50"), Discount: money.MustParse("12.50"), Stock: 340,
		ExpiryDate: &expiry, MinOrderQty: 1, QuotaLimit: &quota, Status: "active",
		UpdatedAt:   synced,
		ProductName: []byte(`{"ar":"بانادول اكسترا 24 قرص","en":"Panadol Extra 24 tablets"}`),
		Product:     &erp.LinkedProduct{Company: "GSK", Barcode: "6221024000123", SKU: "100245", DosageForm: "Tablet"},
	}
}

func TestProductLinksHandlerShape(t *testing.T) {
	f, repo := newLinksFixture(t)
	bare := erp.LinkedOffer{ID: 13, ExternalCode: "100311", LinkSource: "sku_match", VariantID: 91531,
		Price: money.MustParse("95.00"), Discount: money.MustParse("0.00"), Status: "active", Deleted: true}
	repo.links = []erp.LinkedOffer{fullLink(), bare}

	w := f.do("GET", "/products/links?code=100245&limit=50", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", w.Code, w.Body.String())
	}
	if repo.gotOrg != 7 || repo.gotInt != 3 || repo.gotFilt.Code != "100245" || repo.gotFilt.Limit != 50 {
		t.Errorf("repo call = org %d, integration %d, filter %+v", repo.gotOrg, repo.gotInt, repo.gotFilt)
	}
	env := decodeEnvelope(t, w)
	rows := env["data"].([]any)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	a := rows[0].(map[string]any)
	if got, want := keysOf(a), "dawa24ProductId,dawa24VariantId,externalProductCode,lastSyncedAt,linkSource,linkedAt,offer,product,taxPercent"; got != want {
		t.Fatalf("row keys = %s, want %s", got, want)
	}
	if a["externalProductCode"] != "100245" || a["dawa24VariantId"] != float64(91530) || a["dawa24ProductId"] != float64(5501) ||
		a["taxPercent"] != "14.00" || a["linkSource"] != "engine" {
		t.Errorf("link fields = %v", a)
	}
	offer := a["offer"].(map[string]any)
	if got, want := keysOf(offer), "active,barcode,batchNumber,discount,expiryDate,minOrderQty,name,publicPrice,quotaLimit,sku,status,stock,unit,updatedAt"; got != want {
		t.Fatalf("offer keys = %s, want %s", got, want)
	}
	if offer["publicPrice"] != "62.50" || offer["discount"] != "12.50" || offer["stock"] != float64(340) ||
		offer["expiryDate"] != "2027-09-30" || offer["quotaLimit"] != float64(20) || offer["status"] != "active" || offer["active"] != true {
		t.Errorf("offer = %v", offer)
	}
	product := a["product"].(map[string]any)
	if product["nameEn"] != "Panadol Extra 24 tablets" || product["company"] != "GSK" || product["scientificName"] != nil {
		t.Errorf("product = %v", product)
	}

	b := rows[1].(map[string]any)
	if b["product"] != nil || b["taxPercent"] != nil || b["dawa24ProductId"] != nil || b["lastSyncedAt"] != nil {
		t.Errorf("bare row = %v", b)
	}
	bo := b["offer"].(map[string]any)
	if bo["status"] != "deleted" || bo["active"] != false || bo["expiryDate"] != nil || bo["quotaLimit"] != nil || bo["sku"] != nil {
		t.Errorf("bare offer = %v", bo)
	}
	if page := env["page"].(map[string]any); page["nextCursor"] != nil || page["limit"] != float64(50) {
		t.Errorf("page = %v", page)
	}
}

func TestProductLinksHandlerPages(t *testing.T) {
	f, repo := newLinksFixture(t)
	first, second := fullLink(), fullLink()
	second.ID, second.ExternalCode = 20, "100246"
	repo.links = []erp.LinkedOffer{first, second}

	w := f.do("GET", "/products/links?limit=1", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", w.Code, w.Body.String())
	}
	next, _ := decodeEnvelope(t, w)["page"].(map[string]any)["nextCursor"].(string)
	if next == "" {
		t.Fatal("a full page has no nextCursor")
	}
	if w := f.do("GET", "/products/links?cursor="+next, ""); w.Code != http.StatusOK || repo.gotFilt.AfterID != 12 {
		t.Errorf("next page: status %d, afterID %d, want 200 and 12", w.Code, repo.gotFilt.AfterID)
	}
}

func TestProductLinksHandlerRefusals(t *testing.T) {
	cases := []struct {
		name, path string
		scopes     []string
		status     int
		code       string
	}{
		{"scope missing", "/products/links", []string{erp.ScopeOrdersRead}, 403, "ERP_SCOPE_MISSING"},
		{"bad cursor", "/products/links?cursor=not-a-cursor", nil, 400, "ERP_CURSOR_INVALID"},
		{"bad limit", "/products/links?limit=zero", nil, 422, "ERP_VALIDATION"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, _ := newLinksFixture(t, c.scopes...)
			w := f.do("GET", c.path, "")
			if w.Code != c.status {
				t.Fatalf("status = %d, want %d (body %s)", w.Code, c.status, w.Body.String())
			}
			if code := decodeEnvelope(t, w)["error"].(map[string]any)["code"]; code != c.code {
				t.Errorf("code = %v, want %s", code, c.code)
			}
		})
	}
}

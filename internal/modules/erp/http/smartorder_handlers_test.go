package http

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	"github.com/moqasem061-dot/dawa24/internal/modules/erp/provider"
)

// The smart-order idempotency rows share the purchase fake's map under an "so:"
// prefix.
func (r *purchaseHandlerRepo) BeginSmartOrder(ctx context.Context, org, integration int64, ref, sha string) (erp.IdemState, error) {
	return r.BeginIdempotency(ctx, org, integration, "so:"+ref, sha)
}

func (r *purchaseHandlerRepo) FinishSmartOrder(_ context.Context, _, _ int64, ref, _ string, response []byte, _ erp.AuditRecord) error {
	state := r.idem["so:"+ref]
	state.InProgress, state.Replay, state.Response = false, true, response
	r.idem["so:"+ref] = state
	return nil
}

func (r *purchaseHandlerRepo) DeleteSmartOrder(ctx context.Context, org, integration int64, ref string) error {
	return r.DeleteIdempotency(ctx, org, integration, "so:"+ref)
}

type stubDrafter struct {
	calls int
	last  erp.SmartOrderDraftRequest
}

func (d *stubDrafter) Draft(_ context.Context, req erp.SmartOrderDraftRequest) (erp.SmartOrderDraft, error) {
	d.calls++
	d.last = req
	return erp.SmartOrderDraft{PublicID: "0b0f9c1e-0000-4000-8000-000000000001", RunNumber: "SO-2026-000012", State: "draft", Step: 2,
		CreatedAt: time.Date(2026, 11, 24, 9, 30, 0, 0, time.UTC)}, nil
}

func newSmartOrderFixture(t *testing.T, scopes ...string) (*purchaseFixture, *stubDrafter) {
	t.Helper()
	pepper := []byte("smartorder-handler-pepper-32-byt")
	full, prefix, hash, err := erp.GenerateKey("test", pepper)
	if err != nil {
		t.Fatal(err)
	}
	user := int64(5)
	base := &orderHandlerRepo{keys: map[string]erp.KeyAuthRow{prefix: {
		APIKey: erp.APIKey{ID: 1, OrganizationID: 7, IntegrationID: 3, KeyPrefix: prefix, Status: "active",
			Scopes: scopes, WarehouseID: 40, BranchID: 41, BuyingUserID: &user, RateLimitPerMinute: 600, MaxBatchItems: 50000},
		KeyHash: hash, IntegrationStatus: "active", Provider: provider.DefaultProvider,
	}}}
	repo := &purchaseHandlerRepo{orderHandlerRepo: base, idem: map[string]erp.IdemState{}}
	drafter := &stubDrafter{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := erp.NewService(repo, erp.Ports{SmartOrders: drafter}, erp.Config{Pepper: pepper, Tag: "test", DefaultRate: 600, MaxBatchItems: 50000,
		Provider: provider.DefaultProvider, BaseURL: "https://dawa24.example"}, logger)
	return &purchaseFixture{t: t, repo: repo, routes: NewHandler(svc, erp.Config{}, nil, logger).Routes(), key: full}, drafter
}

const smartOrderBodyOK = `{"reference":"PLUGIN-2026-000123","name":"Weekly order","items":[
	{"productName":"Panadol Extra 24 tab","barcode":6221024000123,"sku":"PX24","quantity":3},
	{"productName":"Augmentin 1g","quantity":12}]}`

func TestSmartOrderHandlerCreatesThenReplays(t *testing.T) {
	f, drafter := newSmartOrderFixture(t, erp.ScopeSmartOrderWrite)
	first := f.do("POST", "/smart-orders", smartOrderBodyOK)
	if first.Code != http.StatusCreated {
		t.Fatalf("first status = %d, body %s", first.Code, first.Body.String())
	}
	data := decodeEnvelope(t, first)["data"].(map[string]any)
	if data["smartOrderId"] != "0b0f9c1e-0000-4000-8000-000000000001" || data["runNumber"] != "SO-2026-000012" || data["state"] != "draft" ||
		data["step"] != float64(2) || data["itemCount"] != float64(2) || data["createdAt"] != "2026-11-24T09:30:00Z" ||
		data["continueUrl"] != "https://dawa24.example/customer/smart-order/0b0f9c1e-0000-4000-8000-000000000001/mapping" {
		t.Fatalf("data = %v", data)
	}
	if drafter.last.Items[0].Barcode != "6221024000123" || drafter.last.Name != "Weekly order" {
		t.Fatalf("draft request = %+v", drafter.last)
	}
	second := f.do("POST", "/smart-orders", smartOrderBodyOK)
	if second.Code != http.StatusOK || decodeEnvelope(t, second)["data"].(map[string]any)["smartOrderId"] != data["smartOrderId"] {
		t.Fatalf("replay status = %d, body %s", second.Code, second.Body.String())
	}
	if drafter.calls != 1 {
		t.Fatalf("drafter calls = %d, want 1", drafter.calls)
	}
	conflict := f.do("POST", "/smart-orders", strings.Replace(smartOrderBodyOK, `"quantity":12`, `"quantity":13`, 1))
	if conflict.Code != http.StatusConflict || errorCode(t, conflict) != "ERP_IDEMPOTENCY_CONFLICT" {
		t.Fatalf("conflict = %d %s", conflict.Code, conflict.Body.String())
	}
}

func TestSmartOrderHandlerRejectsBadInput(t *testing.T) {
	f, drafter := newSmartOrderFixture(t, erp.ScopeSmartOrderWrite)
	cases := []struct {
		name, body, code string
		status           int
	}{
		{"bad json", `{"reference":`, "ERP_BAD_JSON", 400},
		{"no reference", `{"items":[{"sku":"X","quantity":1}]}`, "ERP_VALIDATION", 422},
		{"empty", `{"reference":"E","items":[]}`, "ERP_SMART_ORDER_EMPTY", 422},
		{"fractional quantity", `{"reference":"Q1","items":[{"sku":"X","quantity":1.5}]}`, "ERP_SMART_ORDER_ITEM_INVALID", 422},
		{"string quantity", `{"reference":"Q2","items":[{"sku":"X","quantity":"3"}]}`, "ERP_SMART_ORDER_ITEM_INVALID", 422},
		{"missing quantity", `{"reference":"Q3","items":[{"sku":"X"}]}`, "ERP_SMART_ORDER_ITEM_INVALID", 422},
		{"no identifier", `{"reference":"I1","items":[{"sku":"X","quantity":1},{"quantity":2}]}`, "ERP_SMART_ORDER_ITEM_INVALID", 422},
		{"object barcode", `{"reference":"I2","items":[{"barcode":{"a":1},"quantity":2}]}`, "ERP_SMART_ORDER_ITEM_INVALID", 422},
	}
	for _, c := range cases {
		w := f.do("POST", "/smart-orders", c.body)
		if w.Code != c.status || errorCode(t, w) != c.code {
			t.Errorf("%s: status %d code %q, want %d %s (%s)", c.name, w.Code, errorCode(t, w), c.status, c.code, w.Body.String())
		}
	}
	// The item number is in the details and in the message.
	w := f.do("POST", "/smart-orders", `{"reference":"I1","items":[{"sku":"X","quantity":1},{"quantity":2}]}`)
	e := decodeEnvelope(t, w)["error"].(map[string]any)
	if e["details"].(map[string]any)["item"] != float64(2) || !strings.Contains(e["message"].(map[string]any)["en"].(string), "Item 2") {
		t.Fatalf("error = %v", e)
	}
	if drafter.calls != 0 {
		t.Fatalf("drafter called %d times for bad input", drafter.calls)
	}
}

func TestSmartOrderHandlerNeedsScope(t *testing.T) {
	f, drafter := newSmartOrderFixture(t, erp.ScopePurchaseCreate)
	w := f.do("POST", "/smart-orders", smartOrderBodyOK)
	if w.Code != http.StatusForbidden || errorCode(t, w) != "ERP_SCOPE_MISSING" {
		t.Fatalf("status = %d, body %s", w.Code, w.Body.String())
	}
	if drafter.calls != 0 {
		t.Fatalf("drafter called %d times", drafter.calls)
	}
}

func TestSmartOrderHandlerTooManyItems(t *testing.T) {
	f, _ := newSmartOrderFixture(t, erp.ScopeSmartOrderWrite)
	var b strings.Builder
	b.WriteString(`{"reference":"BIG","items":[`)
	for i := 0; i <= erp.SmartOrderItemsMax; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"sku":"X","quantity":1}`)
	}
	b.WriteString(`]}`)
	w := f.do("POST", "/smart-orders", b.String())
	if w.Code != http.StatusUnprocessableEntity || errorCode(t, w) != "ERP_SMART_ORDER_TOO_MANY" {
		t.Fatalf("status = %d, body %.200s", w.Code, w.Body.String())
	}
	var _ = httptest.NewRecorder
}

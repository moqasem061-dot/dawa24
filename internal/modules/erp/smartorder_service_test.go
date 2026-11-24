package erp

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// Smart-order idempotency rows live in the purchase fake's map under an "so:"
// prefix, so one reference can name a purchase order and a smart order.
func (f *fakePurchaseRepo) BeginSmartOrder(ctx context.Context, org, integration int64, ref, sha string) (IdemState, error) {
	return f.BeginIdempotency(ctx, org, integration, "so:"+ref, sha)
}

func (f *fakePurchaseRepo) FinishSmartOrder(_ context.Context, _, _ int64, ref, runNumber string, response []byte, audit AuditRecord) error {
	row, ok := f.poIdem["so:"+ref]
	if !ok {
		return errors.New("no idempotency row")
	}
	row.state, row.orderNumber, row.response = "done", runNumber, response
	f.poAudits = append(f.poAudits, audit)
	return nil
}

func (f *fakePurchaseRepo) DeleteSmartOrder(ctx context.Context, org, integration int64, ref string) error {
	return f.DeleteIdempotency(ctx, org, integration, "so:"+ref)
}

type fakeDrafter struct {
	calls int
	last  SmartOrderDraftRequest
	err   error
}

func (d *fakeDrafter) Draft(_ context.Context, req SmartOrderDraftRequest) (SmartOrderDraft, error) {
	d.calls++
	d.last = req
	if d.err != nil {
		return SmartOrderDraft{}, d.err
	}
	return SmartOrderDraft{PublicID: "0b0f9c1e-0000-4000-8000-000000000001", RunNumber: "SO-2026-000012", State: "draft", Step: 2,
		CreatedAt: time.Date(2026, 11, 24, 9, 30, 0, 0, time.UTC)}, nil
}

func smartOrderFixture(t *testing.T) (*Service, *fakeRepo, *fakeDrafter) {
	t.Helper()
	repo := newFakeRepo()
	drafter := &fakeDrafter{}
	cfg := Config{Pepper: []byte("smartorder-test-pepper-32-bytes!"), Tag: "test", DefaultRate: 600, MaxBatchItems: 50000, Provider: "orgasoft", BaseURL: "https://dawa24.example/"}
	return NewService(repo, Ports{SmartOrders: drafter}, cfg, slog.New(slog.NewTextHandler(io.Discard, nil))), repo, drafter
}

func smartOrderPrincipal() Principal {
	p := buyerPrincipal()
	p.Scopes = []string{ScopeSmartOrderWrite}
	return p
}

func smartOrderRequest() CreateSmartOrderRequest {
	return CreateSmartOrderRequest{Reference: "PLUGIN-1", Name: "Weekly", Items: []SmartOrderItem{
		{ProductName: " Panadol Extra 24 tab ", Barcode: "6221024000123", Quantity: 3},
		{SKU: "PX24", Quantity: 1},
	}}
}

func TestSmartOrderCreatesDraft(t *testing.T) {
	svc, repo, drafter := smartOrderFixture(t)
	res, err := svc.CreateSmartOrder(context.Background(), smartOrderPrincipal(), smartOrderRequest())
	if err != nil {
		t.Fatal(err)
	}
	if res.Replay || res.Row.State != "draft" || res.Row.Step != 2 || res.Row.ItemCount != 2 || res.Row.RunNumber != "SO-2026-000012" {
		t.Fatalf("row = %+v", res.Row)
	}
	if want := "https://dawa24.example/customer/smart-order/0b0f9c1e-0000-4000-8000-000000000001/mapping"; res.Row.ContinueURL != want {
		t.Fatalf("continueUrl = %q, want %q", res.Row.ContinueURL, want)
	}
	if drafter.last.UserID != 5 || drafter.last.BranchID != 41 || drafter.last.OrganizationID != 7 || drafter.last.Items[0].ProductName != "Panadol Extra 24 tab" {
		t.Fatalf("draft request = %+v", drafter.last)
	}
	if len(repo.poAudits) != 1 || repo.poAudits[0].Action != "erp.smartorder.create" {
		t.Fatalf("audits = %+v", repo.poAudits)
	}
}

func TestSmartOrderReplayAndConflict(t *testing.T) {
	svc, _, drafter := smartOrderFixture(t)
	ctx := context.Background()
	first, err := svc.CreateSmartOrder(ctx, smartOrderPrincipal(), smartOrderRequest())
	if err != nil {
		t.Fatal(err)
	}
	again, err := svc.CreateSmartOrder(ctx, smartOrderPrincipal(), smartOrderRequest())
	if err != nil || !again.Replay || again.Row != first.Row {
		t.Fatalf("replay = %+v, err %v, want %+v", again, err, first.Row)
	}
	if drafter.calls != 1 {
		t.Fatalf("drafter calls = %d, want 1", drafter.calls)
	}
	changed := smartOrderRequest()
	changed.Items[0].Quantity = 4
	_, err = svc.CreateSmartOrder(ctx, smartOrderPrincipal(), changed)
	wantCode(t, err, "ERP_IDEMPOTENCY_CONFLICT")
}

func TestSmartOrderValidation(t *testing.T) {
	svc, _, drafter := smartOrderFixture(t)
	ctx := context.Background()
	item := func(mod func(*SmartOrderItem)) CreateSmartOrderRequest {
		it := SmartOrderItem{ProductName: "Panadol", Quantity: 1}
		mod(&it)
		return CreateSmartOrderRequest{Reference: "V", Items: []SmartOrderItem{{ProductName: "ok", Quantity: 1}, it}}
	}
	many := make([]SmartOrderItem, SmartOrderItemsMax+1)
	for i := range many {
		many[i] = SmartOrderItem{SKU: "X", Quantity: 1}
	}
	cases := []struct {
		name string
		req  CreateSmartOrderRequest
		code string
		item int
	}{
		{"no reference", CreateSmartOrderRequest{Items: []SmartOrderItem{{SKU: "X", Quantity: 1}}}, "ERP_VALIDATION", 0},
		{"long reference", CreateSmartOrderRequest{Reference: strings.Repeat("r", 101), Items: []SmartOrderItem{{SKU: "X", Quantity: 1}}}, "ERP_VALIDATION", 0},
		{"long name", CreateSmartOrderRequest{Reference: "R", Name: strings.Repeat("n", 121), Items: []SmartOrderItem{{SKU: "X", Quantity: 1}}}, "ERP_VALIDATION", 0},
		{"empty", CreateSmartOrderRequest{Reference: "R"}, "ERP_SMART_ORDER_EMPTY", 0},
		{"too many", CreateSmartOrderRequest{Reference: "R", Items: many}, "ERP_SMART_ORDER_TOO_MANY", 0},
		{"no identifier", item(func(i *SmartOrderItem) { i.ProductName = "  " }), "ERP_SMART_ORDER_ITEM_INVALID", 2},
		{"zero quantity", item(func(i *SmartOrderItem) { i.Quantity = 0 }), "ERP_SMART_ORDER_ITEM_INVALID", 2},
		{"huge quantity", item(func(i *SmartOrderItem) { i.Quantity = 100001 }), "ERP_SMART_ORDER_ITEM_INVALID", 2},
		{"long barcode", item(func(i *SmartOrderItem) { i.Barcode = strings.Repeat("1", 65) }), "ERP_SMART_ORDER_ITEM_INVALID", 2},
	}
	for _, c := range cases {
		_, err := svc.CreateSmartOrder(ctx, smartOrderPrincipal(), c.req)
		wantCode(t, err, c.code)
		if c.item > 0 && err.(*Error).Details["item"] != c.item {
			t.Errorf("%s: item = %v, want %d", c.name, err.(*Error).Details["item"], c.item)
		}
	}
	if drafter.calls != 0 {
		t.Fatalf("drafter called %d times for bad input", drafter.calls)
	}
}

func TestSmartOrderNotAllowed(t *testing.T) {
	svc, repo, drafter := smartOrderFixture(t)
	ctx := context.Background()
	p := smartOrderPrincipal()
	p.Scopes = []string{ScopePurchaseCreate}
	_, err := svc.CreateSmartOrder(ctx, p, smartOrderRequest())
	wantCode(t, err, "ERP_SCOPE_MISSING")

	p = smartOrderPrincipal()
	p.BuyingUserID = nil
	_, err = svc.CreateSmartOrder(ctx, p, smartOrderRequest())
	wantCode(t, err, "ERP_SMART_ORDER_NOT_ALLOWED")
	p = smartOrderPrincipal()
	p.BranchID = 0
	_, err = svc.CreateSmartOrder(ctx, p, smartOrderRequest())
	wantCode(t, err, "ERP_SMART_ORDER_NOT_ALLOWED")

	repo.validMember = false
	_, err = svc.CreateSmartOrder(ctx, smartOrderPrincipal(), smartOrderRequest())
	wantCode(t, err, "ERP_SMART_ORDER_NOT_ALLOWED")
	if drafter.calls != 0 {
		t.Fatalf("drafter called %d times", drafter.calls)
	}
}

func TestSmartOrderRefusalFreesReference(t *testing.T) {
	svc, _, drafter := smartOrderFixture(t)
	ctx := context.Background()
	drafter.err = NewError("ERP_SMART_ORDER_NOT_ALLOWED", 403, map[string]any{"reason": "branch_unusable"})
	_, err := svc.CreateSmartOrder(ctx, smartOrderPrincipal(), smartOrderRequest())
	wantCode(t, err, "ERP_SMART_ORDER_NOT_ALLOWED")
	drafter.err = errors.New("boom")
	_, err = svc.CreateSmartOrder(ctx, smartOrderPrincipal(), smartOrderRequest())
	wantCode(t, err, "ERP_INTERNAL")
	drafter.err = nil
	res, err := svc.CreateSmartOrder(ctx, smartOrderPrincipal(), smartOrderRequest())
	if err != nil || res.Replay {
		t.Fatalf("retry after refusal = %+v, %v", res, err)
	}
}

func TestSmartOrderInProgressAndStale(t *testing.T) {
	svc, repo, drafter := smartOrderFixture(t)
	ctx := context.Background()
	repo.poIdem["so:PLUGIN-1"] = &fakeIdem{sha: smartOrderDigest(mustNormalize(t, smartOrderRequest())), state: "in_progress", started: time.Now()}
	_, err := svc.CreateSmartOrder(ctx, smartOrderPrincipal(), smartOrderRequest())
	wantCode(t, err, "ERP_SMART_ORDER_IN_PROGRESS")
	repo.poIdem["so:PLUGIN-1"].started = time.Now().Add(-time.Hour)
	res, err := svc.CreateSmartOrder(ctx, smartOrderPrincipal(), smartOrderRequest())
	if err != nil || res.Replay || drafter.calls != 1 {
		t.Fatalf("stale retake = %+v, %v, calls %d", res, err, drafter.calls)
	}
}

func mustNormalize(t *testing.T, req CreateSmartOrderRequest) CreateSmartOrderRequest {
	t.Helper()
	out, err := normalizeSmartOrder(req)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

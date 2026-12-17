package main

import (
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	"github.com/moqasem061-dot/dawa24/internal/modules/smartorder"
	"github.com/moqasem061-dot/dawa24/internal/modules/smartorder/pipeline"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
)

// TestAutopilotUncertain pins which matches are ordered without a person.
func TestAutopilotUncertain(t *testing.T) {
	cases := []struct {
		name string
		line smartorder.Line
		want bool
	}{
		{"barcode", smartorder.Line{MatchBasis: "identifier", MatchConfidence: 0.5}, false},
		{"saved decision", smartorder.Line{MatchBasis: "knowledge_human", MatchConfidence: 0.6}, false},
		{"exact name", smartorder.Line{MatchBasis: "exact", MatchConfidence: 0.7}, false},
		{"strong similarity", smartorder.Line{MatchBasis: "similarity", MatchConfidence: 0.95}, false},
		{"weak similarity", smartorder.Line{MatchBasis: "similarity", MatchConfidence: 0.86}, true},
		{"weak ai", smartorder.Line{MatchBasis: "ai", MatchConfidence: 0.80}, true},
		{"corrected by user", smartorder.Line{MatchBasis: "similarity", MatchConfidence: 0.5, CorrectedByUser: true}, false},
		{"confirmed", smartorder.Line{MatchState: "confirmed", MatchBasis: "similarity", MatchConfidence: 0.5}, false},
		{"legacy sku", smartorder.Line{MatchMethod: smartorder.MethodSKU, MatchConfidence: 0.5}, false},
		{"legacy fuzzy weak", smartorder.Line{MatchMethod: smartorder.MethodFuzzy, MatchConfidence: 0.87}, true},
	}
	for _, c := range cases {
		l := c.line
		if got := autopilotUncertain(&l); got != c.want {
			t.Errorf("%s: uncertain = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestERPCSVMappingIsExact: the autopilot maps the drafter's own CSV by its
// headers, every column, with no guessing.
func TestERPCSVMappingIsExact(t *testing.T) {
	content, err := smartOrderCSV([]erp.SmartOrderItem{
		{ProductName: "بانادول اكسترا", SKU: "PX24", Barcode: "6221024000123", Quantity: 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := pipeline.Inspect(content, "list.csv")
	if err != nil {
		t.Fatal(err)
	}
	got := erpCSVMapping(parsed.Headers)
	want := map[int]string{0: "product_name", 1: "sku", 2: "barcode", 3: "quantity"}
	for col, field := range want {
		if got[col] != field {
			t.Errorf("column %d = %q, want %q (headers %q)", col, got[col], field, parsed.Headers)
		}
	}
	m := &smartorder.Mapping{HeaderRow: parsed.HeaderRow, Fields: got}
	lines, err := pipeline.Stage(content, "list.csv", m, 1, 1)
	if err != nil || len(lines) != 1 {
		t.Fatalf("stage: %v, %d lines", err, len(lines))
	}
	if l := lines[0]; l.RawName != "بانادول اكسترا" || l.RawSKU != "PX24" || l.RawBarcode != "6221024000123" || l.ImportedQty == nil || *l.ImportedQty != 3 {
		t.Fatalf("staged line = %+v", l)
	}
}

func TestSmartOrderState(t *testing.T) {
	id := int64(9)
	cases := []struct {
		name     string
		run      smartorder.Run
		finished bool
		skipped  int
		want     string
	}{
		{"queued", smartorder.Run{Status: smartorder.StatusQueued}, false, 0, erp.SmartOrderStateProcessing},
		{"completed, still placing", smartorder.Run{Status: smartorder.StatusCompleted}, false, 0, erp.SmartOrderStateProcessing},
		{"nothing orderable", smartorder.Run{Status: smartorder.StatusCompleted}, true, 3, erp.SmartOrderStateNotOrdered},
		{"all ordered", smartorder.Run{Status: smartorder.StatusPlaced, OrderID: &id}, true, 0, erp.SmartOrderStateOrdered},
		{"some skipped", smartorder.Run{Status: smartorder.StatusPlaced, OrderID: &id}, true, 1, erp.SmartOrderStatePartiallyOrdered},
		{"left at mapping", smartorder.Run{Status: smartorder.StatusMapping}, false, 0, erp.SmartOrderStateNeedsReview},
		{"failed", smartorder.Run{Status: smartorder.StatusFailed}, true, 0, erp.SmartOrderStateFailed},
	}
	for _, c := range cases {
		r := c.run
		if got := smartOrderState(&r, c.finished, 0, c.skipped); got != c.want {
			t.Errorf("%s: state = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestVendorLimitRefusal(t *testing.T) {
	err := apperr.Validation("checkout.vendor_min_not_met", "below", map[string]string{"vendor_org_id": "812"})
	id, reason, ok := vendorLimitRefusal(err)
	if !ok || id != 812 || reason != autoSkipVendorMinimum {
		t.Fatalf("got %d %q %v", id, reason, ok)
	}
	if _, _, ok := vendorLimitRefusal(apperr.Validation("checkout.empty_cart", "x", nil)); ok {
		t.Fatal("an unrelated refusal was read as a supplier limit")
	}
}

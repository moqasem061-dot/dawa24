package http

import (
	"fmt"
	"strings"
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
)

// seedSync replaces the items of the fixture's first sync with a controlled
// set and returns its id; counts follow the item states.
func seedSync(t *testing.T, h *syncFixture, items []*storedItem) string {
	t.Helper()
	id := h.syncID(t)
	var counts [5]int
	for _, it := range items {
		switch it.state {
		case "created":
			counts[0]++
		case "updated":
			counts[1]++
		case "unchanged":
			counts[2]++
		case "needs_review":
			counts[3]++
		case "failed":
			counts[4]++
		}
	}
	h.repo.items["1"] = items
	h.repo.batches[id].counts = counts
	h.repo.batches[id].itemCount = len(items)
	return id
}

func mixedItems() []*storedItem {
	return []*storedItem{
		{externalCode: "A", state: "created", variantID: 11, productName: `{"ar":"بنادول","en":"Panadol"}`},
		{externalCode: "B", state: "updated", variantID: 12, productName: `{"ar":"أوجمنتين","en":"Augmentin"}`},
		{externalCode: "C", state: "unchanged", variantID: 13},
		{externalCode: "D", state: "needs_review"},
		{externalCode: "E", state: "failed"},
	}
}

func decodeItems(t *testing.T, body []byte) []map[string]any {
	t.Helper()
	env := decodeSyncEnvelope(t, body)
	raw, _ := env["data"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, r := range raw {
		out = append(out, r.(map[string]any))
	}
	return out
}

func TestSyncItemsCarryLinkedFields(t *testing.T) {
	h := syncHandlerFixture(t)
	id := seedSync(t, h, mixedItems())
	items := decodeItems(t, h.get("/products/sync/"+id+"/items").Body.Bytes())
	if len(items) != 5 {
		t.Fatalf("items = %d", len(items))
	}
	for _, it := range items {
		if got, want := keysOf(it), "code,dawa24VariantId,externalProductCode,linked,message,position,product,productName,state"; got != want {
			t.Fatalf("item keys = %s, want %s", got, want)
		}
	}
	a := items[0]
	if a["linked"] != true || a["dawa24VariantId"] != float64(11) {
		t.Errorf("linked item = %v", a)
	}
	if name, _ := a["productName"].(map[string]any); name["en"] != "Panadol" || name["ar"] == "" {
		t.Errorf("productName = %v", a["productName"])
	}
	c := items[2] // linked, but no product name loaded
	if c["linked"] != true || c["productName"] != nil {
		t.Errorf("unchanged item = %v", c)
	}
	for _, it := range items[3:] {
		if it["linked"] != false || it["dawa24VariantId"] != nil || it["productName"] != nil {
			t.Errorf("unlinked item = %v", it)
		}
	}
}

func TestSyncItemsCarryLinkedProductDetails(t *testing.T) {
	h := syncHandlerFixture(t)
	items := mixedItems()
	items[0].product = &erp.LinkedProduct{Barcode: "6221024000123", SKU: "100245", Company: "GSK", DosageForm: " ", Category: []byte(`{"ar":"مسكنات","en":"Pain relief"}`)}
	id := seedSync(t, h, items)
	got := decodeItems(t, h.get("/products/sync/"+id+"/items").Body.Bytes())

	p, ok := got[0]["product"].(map[string]any)
	if !ok {
		t.Fatalf("product = %v, want an object", got[0]["product"])
	}
	want := map[string]any{"nameAr": "بنادول", "nameEn": "Panadol", "company": "GSK", "barcode": "6221024000123", "sku": "100245"}
	for k, v := range want {
		if p[k] != v {
			t.Errorf("product.%s = %v, want %v", k, p[k], v)
		}
	}
	for _, k := range []string{"scientificName", "activeIngredient", "dosageForm", "concentration", "unit"} {
		if p[k] != nil {
			t.Errorf("product.%s = %v, want null when the catalog has no value", k, p[k])
		}
	}
	if c, _ := p["category"].(map[string]any); c["en"] != "Pain relief" {
		t.Errorf("product.category = %v", p["category"])
	}
	for _, it := range got[1:] {
		if it["product"] != nil {
			t.Errorf("item %v: product = %v, want null", it["externalProductCode"], it["product"])
		}
	}
}

func TestSyncItemsStateLinkedGroup(t *testing.T) {
	h := syncHandlerFixture(t)
	id := seedSync(t, h, mixedItems())
	items := decodeItems(t, h.get("/products/sync/"+id+"/items?state=linked").Body.Bytes())
	if len(items) != 3 {
		t.Fatalf("linked items = %d, want 3", len(items))
	}
	for _, it := range items {
		if it["linked"] != true {
			t.Errorf("not linked: %v", it)
		}
	}
	if got := decodeItems(t, h.get("/products/sync/"+id+"/items?state=failed").Body.Bytes()); len(got) != 1 {
		t.Errorf("failed items = %d, want 1", len(got))
	}
}

func TestSyncItemsBadStateIs422(t *testing.T) {
	h := syncHandlerFixture(t)
	id := seedSync(t, h, mixedItems())
	w := h.get("/products/sync/" + id + "/items?state=bogus")
	if w.Code != 422 || !strings.Contains(w.Body.String(), "ERP_VALIDATION") || !strings.Contains(w.Body.String(), `"state"`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestSyncStatusResultsGroups(t *testing.T) {
	h := syncHandlerFixture(t)
	id := seedSync(t, h, mixedItems())
	env := decodeSyncEnvelope(t, h.get("/products/sync/"+id).Body.Bytes())
	data := env["data"].(map[string]any)
	if got, want := keysOf(data), "acceptedAt,clientBatchId,counts,finishedAt,itemCount,results,startedAt,state,syncId"; got != want {
		t.Fatalf("data keys = %s, want %s", got, want)
	}
	results := data["results"].(map[string]any)
	if got, want := keysOf(results), "failed,linked,needsReview"; got != want {
		t.Fatalf("results keys = %s, want %s", got, want)
	}
	wantCounts := map[string]float64{"linked": 3, "needsReview": 1, "failed": 1}
	for key, want := range wantCounts {
		g := results[key].(map[string]any)
		if got, wantKeys := keysOf(g), "count,items,more,next"; got != wantKeys {
			t.Fatalf("%s keys = %s", key, got)
		}
		if g["count"] != want || float64(len(g["items"].([]any))) != want || g["more"] != false {
			t.Errorf("%s = %v", key, g)
		}
	}
	linked := results["linked"].(map[string]any)
	if linked["next"] != "/erp/v1/products/sync/"+id+"/items?state=linked" {
		t.Errorf("next = %v", linked["next"])
	}
	first := linked["items"].([]any)[0].(map[string]any)
	if first["dawa24VariantId"] != float64(11) || first["linked"] != true {
		t.Errorf("first linked row = %v", first)
	}
}

func TestSyncStatusResultsCappedAt100(t *testing.T) {
	h := syncHandlerFixture(t)
	var items []*storedItem
	for i := 0; i < 130; i++ {
		items = append(items, &storedItem{externalCode: fmt.Sprintf("P%d", i), state: "created", variantID: int64(i + 1)})
	}
	id := seedSync(t, h, items)
	env := decodeSyncEnvelope(t, h.get("/products/sync/"+id).Body.Bytes())
	results := env["data"].(map[string]any)["results"].(map[string]any)
	linked := results["linked"].(map[string]any)
	if linked["count"] != float64(130) || len(linked["items"].([]any)) != 100 || linked["more"] != true {
		t.Errorf("linked = count %v items %d more %v", linked["count"], len(linked["items"].([]any)), linked["more"])
	}
	empty := results["failed"].(map[string]any)
	if empty["count"] != float64(0) || len(empty["items"].([]any)) != 0 || empty["more"] != false {
		t.Errorf("failed = %v", empty)
	}
}

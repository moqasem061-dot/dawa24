package pipeline

import "testing"

// TestInspectReadsOrderQuantityHeaders pins the order-list vocabulary: the
// headers pharmacy systems and ERP exports actually use for "how many to buy".
// The shared stock vocabulary blocks "طلب" and "order" (they name a supplier's
// minimum order there), which left these columns unmapped and every line at the
// default quantity.
func TestInspectReadsOrderQuantityHeaders(t *testing.T) {
	for _, header := range []string{
		"الكمية المطلوبة", "كمية الطلب", "المطلوب", "عدد العلب", "النواقص",
		"Order Qty", "Ordered Quantity", "Requested Qty", "Qty to order", "Boxes",
	} {
		got := inspectRows(t, [][]string{
			{"اسم الصنف", header},
			{"بانادول اكسترا 24 قرص", "5"},
			{"كونجستال 20 قرص", "3"},
			{"اوجمنتين 1 جم 14 قرص", "2"},
		})
		if got.Detected[1] != "quantity" {
			t.Errorf("%q should map to quantity, got %q", header, got.Detected[1])
		}
		if got.Detected[0] != "product_name" {
			t.Errorf("with %q, the name column should stay product_name, got %q", header, got.Detected[0])
		}
	}
}

// TestInspectOrderNameAndCodeHeaders covers identity headers from ERP exports.
func TestInspectOrderNameAndCodeHeaders(t *testing.T) {
	got := inspectRows(t, [][]string{
		{"Drug Name", "Item Number", "Barcode", "Order Qty"},
		{"Panadol Extra 24 Tabs", "10023", "6221234567890", "5"},
		{"Congestal 20 Tabs", "10024", "6221234567891", "3"},
	})
	want := map[int]string{0: "product_name", 1: "sku", 2: "barcode", 3: "quantity"}
	for col, field := range want {
		if got.Detected[col] != field {
			t.Errorf("column %d: expected %q, got %q", col, field, got.Detected[col])
		}
	}
}

// TestInspectPriceColumnIsNeverQuantity guards the other direction: widening
// the quantity vocabulary must not pull a money column in.
func TestInspectPriceColumnIsNeverQuantity(t *testing.T) {
	got := inspectRows(t, [][]string{
		{"اسم الصنف", "سعر الطلب", "الكمية المطلوبة"},
		{"بانادول", "45.50", "5"},
		{"كونجستال", "30.00", "3"},
	})
	if got.Detected[1] == "quantity" {
		t.Errorf("a price column was mapped to quantity")
	}
	if got.Detected[2] != "quantity" {
		t.Errorf("الكمية المطلوبة should map to quantity, got %q", got.Detected[2])
	}
}

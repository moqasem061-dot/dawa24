package orgasoft

import (
	"errors"
	"strings"
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp/provider"
)

// An oversized batch must be refused while streaming, before every item is
// materialised: a small compressed body can carry millions of "{}" items.
func TestDecodeProductBatchLimitStopsAtCap(t *testing.T) {
	p := &Orgasoft{}
	body := `{"items":[` + strings.TrimSuffix(strings.Repeat(`{"ItemId":1},`, 6), ",") + `]}`

	if _, err := p.DecodeProductBatchLimit([]byte(body), 5); !errors.Is(err, provider.ErrTooManyItems) {
		t.Fatalf("6 items with cap 5: err = %v; want ErrTooManyItems", err)
	}
	batch, err := p.DecodeProductBatchLimit([]byte(body), 6)
	if err != nil || len(batch.Items) != 6 {
		t.Fatalf("6 items with cap 6: %d items, err %v", len(batch.Items), err)
	}
	if batch, err := p.DecodeProductBatch([]byte(body)); err != nil || len(batch.Items) != 6 {
		t.Fatalf("uncapped decode: %d items, err %v", len(batch.Items), err)
	}
	if _, err := p.DecodeProductBatchLimit([]byte(`{"items":{"a":1}}`), 5); err == nil {
		t.Fatal("non-array items accepted")
	}
	if batch, err := p.DecodeProductBatchLimit([]byte(`{"items":null}`), 5); err != nil || len(batch.Items) != 0 {
		t.Fatalf("null items: %v %v", batch.Items, err)
	}
}

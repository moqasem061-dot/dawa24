package erp

import (
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/shared/matchflow"
)

// The per-sync review screen lists only what that sync flagged, and its
// "Ignore all" closes only those items, with one audit row.
func TestBatchReviewScopesToOneSync(t *testing.T) {
	f := newProcessFixture(t, matchflow.StateNeedsReview)
	first := f.accept(intakeItem("A1", "2.00"), intakeItem("A2", "2.00"))
	if err := f.svc.ProcessChunk(f.tenantCtx, first.ID, 0); err != nil {
		t.Fatal(err)
	}
	second := f.accept(intakeItem("B1", "2.00"))
	if err := f.svc.ProcessChunk(f.tenantCtx, second.ID, 0); err != nil {
		t.Fatal(err)
	}

	items, err := f.svc.ListBatchReview(testCtx, f.org, first.ID, Page{Limit: PageDefault})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].ExternalCode != "A1" || items[1].ExternalCode != "A2" {
		t.Fatalf("first sync review = %+v, want A1, A2", items)
	}

	audits := len(f.repo.fakeSync.audits)
	count, err := f.svc.DismissBatchReview(testCtx, f.org, first.ID, 9)
	if err != nil || count != 2 {
		t.Fatalf("dismiss all = %d, %v; want 2", count, err)
	}
	if len(f.repo.fakeSync.audits) != audits+1 || f.repo.fakeSync.audits[len(f.repo.fakeSync.audits)-1].Action != "erp.review.dismiss_batch" {
		t.Fatalf("audits = %+v, want one dismiss_batch row", f.repo.fakeSync.audits[audits:])
	}
	if left, _ := f.svc.ListBatchReview(testCtx, f.org, first.ID, Page{Limit: PageDefault}); len(left) != 0 {
		t.Fatalf("first sync review after ignore all = %+v", left)
	}
	other, _ := f.svc.ListBatchReview(testCtx, f.org, second.ID, Page{Limit: PageDefault})
	if len(other) != 1 || other[0].ExternalCode != "B1" || other[0].State != "open" {
		t.Fatalf("second sync review = %+v, want B1 still open", other)
	}
	// The sync items themselves are untouched: the ERP API keeps reporting them.
	if row := f.item("B1"); row.State != "needs_review" {
		t.Fatalf("B1 item = %+v", row)
	}
}

func TestBatchReviewForeignBatchIsNotFound(t *testing.T) {
	f := newProcessFixture(t, matchflow.StateNeedsReview)
	batch := f.accept(intakeItem("X1", "2.00"))
	if err := f.svc.ProcessChunk(f.tenantCtx, batch.ID, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ListBatchReview(testCtx, f.org+1, batch.ID, Page{Limit: PageDefault}); err == nil {
		t.Fatal("foreign org listed another org's sync review")
	}
	if _, err := f.svc.DismissBatchReview(testCtx, f.org+1, batch.ID, 9); err == nil {
		t.Fatal("foreign org dismissed another org's sync review")
	}
	if items, _ := f.svc.ListBatchReview(testCtx, f.org, batch.ID, Page{Limit: PageDefault}); len(items) != 1 {
		t.Fatalf("own review = %+v, want X1 still open", items)
	}
}

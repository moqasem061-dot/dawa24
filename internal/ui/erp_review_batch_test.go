package ui

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
)

// The per-sync review screen: only the items that sync flagged, its "Ignore
// all" closes only those, and the sync page links here instead of the general
// review queue.

type batchReviewFakeRepo struct {
	*reviewFakeRepo
	batch erp.SyncBatch
	codes map[string]bool // the codes the batch marked needs_review
}

func (r *batchReviewFakeRepo) GetBatchByPublicID(_ context.Context, orgID int64, publicID string) (erp.SyncBatch, error) {
	if r.batch.OrganizationID != orgID || r.batch.PublicID != publicID {
		return erp.SyncBatch{}, erp.ErrNotFound
	}
	return r.batch, nil
}

func (r *batchReviewFakeRepo) GetBatchByID(_ context.Context, orgID, batchID int64) (erp.SyncBatch, error) {
	if r.batch.OrganizationID != orgID || r.batch.ID != batchID {
		return erp.SyncBatch{}, erp.ErrNotFound
	}
	return r.batch, nil
}

func (r *batchReviewFakeRepo) inBatch(orgID int64, item *erp.ReviewItem) bool {
	return item.OrganizationID == orgID && item.State == "open" &&
		item.IntegrationID == r.batch.IntegrationID && r.codes[item.ExternalCode]
}

func (r *batchReviewFakeRepo) ListBatchReview(_ context.Context, orgID, _ int64, _ erp.Page) ([]erp.ReviewItem, error) {
	var out []erp.ReviewItem
	for _, item := range r.items {
		if r.inBatch(orgID, item) {
			out = append(out, *item)
		}
	}
	return out, nil
}

func (r *batchReviewFakeRepo) DismissBatchReview(_ context.Context, orgID, _, _ int64, _ erp.AuditRecord) (int64, error) {
	var count int64
	for _, item := range r.items {
		if r.inBatch(orgID, item) {
			item.State = "dismissed"
			count++
		}
	}
	if count > 0 {
		r.auditCount++
	}
	return count, nil
}

func batchReviewFixture(t *testing.T) (*UIHandler, *batchReviewFakeRepo) {
	t.Helper()
	repo := &batchReviewFakeRepo{
		reviewFakeRepo: &reviewFakeRepo{items: map[int64]*erp.ReviewItem{
			10: {ID: 10, OrganizationID: 1, IntegrationID: 3, ExternalCode: "R-10", ReasonCode: "ERP_ITEM_MATCH_REVIEW", State: "open"},
			11: {ID: 11, OrganizationID: 1, IntegrationID: 3, ExternalCode: "R-11", ReasonCode: "ERP_ITEM_MATCH_REVIEW", State: "open"},
		}},
		batch: erp.SyncBatch{ID: 55, PublicID: "55", OrganizationID: 1, IntegrationID: 3},
		codes: map[string]bool{"R-10": true},
	}
	svc := erp.NewService(repo, erp.Ports{VariantWriter: reviewWriterFake{}},
		erp.Config{Pepper: []byte("review-pepper-32-bytes-long!"), Tag: "test",
			DefaultRate: 600, MaxBatchItems: 50000, Provider: "orgasoft"},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	handler := NewUIHandler(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	handler.SetERP(svc)
	return handler, repo
}

func batchReviewActorCtx() context.Context {
	actor := authctx.Actor{UserID: 9, OrganizationID: 1, OrgID: 1, OrgType: "vendor", OrgStatus: "approved", Permissions: []string{"vendor.*"}}
	return authctx.WithActor(context.Background(), actor)
}

func TestErpBatchReviewPageListsOnlyThatSync(t *testing.T) {
	handler, _ := batchReviewFixture(t)
	req := httptest.NewRequest("GET", "/vendor/integrations/activity/syncs/55/review", nil).WithContext(batchReviewActorCtx())
	w := httptest.NewRecorder()
	reviewTestRoutes(handler).ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("status = %d (%s)", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, "R-10") {
		t.Error("the sync's own review item is missing")
	}
	if strings.Contains(body, "R-11") {
		t.Error("an item another sync flagged is on this sync's review page")
	}
	if !strings.Contains(body, "/vendor/integrations/activity/syncs/55/review/dismiss-all") {
		t.Error("the Ignore all form is missing")
	}
	if !strings.Contains(body, `name="sync" value="55"`) {
		t.Error("single actions do not return to the sync's review page")
	}
}

func TestErpBatchReviewIgnoreAll(t *testing.T) {
	handler, repo := batchReviewFixture(t)
	req := httptest.NewRequest("POST", "/vendor/integrations/activity/syncs/55/review/dismiss-all", nil).WithContext(batchReviewActorCtx())
	w := httptest.NewRecorder()
	reviewTestRoutes(handler).ServeHTTP(w, req)
	if w.Code != 303 && w.Code != 302 {
		t.Fatalf("status = %d (%s)", w.Code, w.Body.String())
	}
	if loc := w.Header().Get("Location"); !strings.HasPrefix(loc, "/vendor/integrations/activity/syncs/55/review") {
		t.Errorf("redirect = %q, want the sync's review page", loc)
	}
	if repo.items[10].State != "dismissed" {
		t.Errorf("item 10 = %s, want dismissed", repo.items[10].State)
	}
	if repo.items[11].State != "open" {
		t.Errorf("item 11 = %s, want untouched (another sync)", repo.items[11].State)
	}
}

func TestErpBatchReviewForeignSyncIsNotFound(t *testing.T) {
	handler, repo := batchReviewFixture(t)
	repo.batch.OrganizationID = 2
	req := httptest.NewRequest("POST", "/vendor/integrations/activity/syncs/55/review/dismiss-all", nil).WithContext(batchReviewActorCtx())
	w := httptest.NewRecorder()
	reviewTestRoutes(handler).ServeHTTP(w, req)
	if loc := w.Header().Get("Location"); strings.Contains(loc, "/syncs/55/review") {
		t.Errorf("redirect = %q, want back to the sync list", loc)
	}
	if repo.items[10].State != "open" {
		t.Error("another organization's sync review was dismissed")
	}
}

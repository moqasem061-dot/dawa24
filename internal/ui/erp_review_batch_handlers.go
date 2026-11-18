package ui

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
	"github.com/moqasem061-dot/dawa24/internal/ui/pages"
)

// The per-sync review screen: the open review items one product sync flagged,
// with the same link / dismiss actions as the organisation-wide screen plus an
// "Ignore all" for that sync. Everything here is Dawa24-side only: the ERP API,
// the sync's items and the links are unchanged by these pages.

// erpBatchReviewURL is the per-sync review screen of one sync (its public id).
func erpBatchReviewURL(publicID string) string { return pages.ErpSyncReviewPath(publicID) }

// erpReviewBack is where a single resolve / dismiss returns: the sync's own
// review screen when the form came from one, otherwise the general screen.
func erpReviewBack(r *http.Request) string {
	if sync := r.FormValue("sync"); sync != "" {
		if _, ok := erp.ParseShortID(sync); ok {
			return erpBatchReviewURL(sync)
		}
	}
	return "/vendor/integrations/review"
}

// erpBatchFromRoute resolves the {id} route param to the actor's own batch.
func (h *UIHandler) erpBatchFromRoute(r *http.Request, orgID int64) (erp.SyncBatch, bool) {
	id := chi.URLParam(r, "id")
	if _, ok := erp.ParseShortID(id); !ok {
		return erp.SyncBatch{}, false
	}
	batch, err := h.erpSvc.BatchStatus(r.Context(), orgID, id)
	if err != nil {
		return erp.SyncBatch{}, false
	}
	return batch, true
}

func (h *UIHandler) ErpBatchReviewPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lang, dir := resolveLocale(r)
	actor, ok := authctx.From(ctx)
	if !ok {
		erpLoginRedirect(w, r)
		return
	}
	back := "/vendor/integrations/activity?tab=syncs"
	if h.erpSvc == nil {
		h.redirectWithNotice(w, r, back, "error", i18n.T(lang, "common.service_unavailable"))
		return
	}
	org := erpActorOrg(actor)
	batch, found := h.erpBatchFromRoute(r, org)
	if !found {
		h.redirectWithNotice(w, r, back, "error", h.erpMessage(erp.NewError("ERP_SYNC_NOT_FOUND", 404, nil), lang))
		return
	}
	items, err := h.erpSvc.ListBatchReview(ctx, org, batch.ID, erp.Page{Limit: erp.PageDefault})
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	data := pages.ErpReviewData{Audience: "vendor", Items: items, SyncID: batch.PublicID}
	data.NoticeKind, data.NoticeMessage = noticeFrom(r)
	h.renderPage(ctx, w, "render erp batch review page", pages.ErpReviewPage(data, lang, dir))
}

// ErpBatchReviewDismissAll is the per-sync "Ignore all".
func (h *UIHandler) ErpBatchReviewDismissAll(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lang := langOf(r)
	actor, ok := authctx.From(ctx)
	if !ok {
		erpLoginRedirect(w, r)
		return
	}
	back := "/vendor/integrations/activity?tab=syncs"
	if h.erpSvc == nil {
		h.redirectWithNotice(w, r, back, "error", i18n.T(lang, "common.service_unavailable"))
		return
	}
	org := erpActorOrg(actor)
	batch, found := h.erpBatchFromRoute(r, org)
	if !found {
		h.redirectWithNotice(w, r, back, "error", h.erpMessage(erp.NewError("ERP_SYNC_NOT_FOUND", 404, nil), lang))
		return
	}
	back = erpBatchReviewURL(batch.PublicID)
	count, err := h.erpSvc.DismissBatchReview(ctx, org, batch.ID, actor.UserID)
	if err != nil {
		h.redirectWithNotice(w, r, back, "error", h.erpMessage(err, lang))
		return
	}
	translate := i18n.T // local alias keeps the printf vet check off the dynamic key
	h.redirectWithNotice(w, r, back, "success",
		fmt.Sprintf(translate(lang, "erp.review.ignored_all"), strconv.FormatInt(count, 10)))
}

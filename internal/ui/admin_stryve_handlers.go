package ui

import (
	"github.com/go-chi/chi/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
	"github.com/moqasem061-dot/dawa24/internal/ui/pages"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const adminStryvePath = "/admin/payments/stryve"

func (h *UIHandler) adminStryveSession(w http.ResponseWriter, r *http.Request) (authctx.Actor, bool) {
	noStore(w)
	actor, ok := authctx.From(r.Context())
	if !ok || !actor.IsStaff || actor.UserID <= 0 || h.supplierAdmin == nil {
		http.NotFound(w, r)
		return actor, false
	}
	return actor, true
}

func (h *UIHandler) AdminStryvePage(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.adminStryveSession(w, r); !ok {
		return
	}
	query := r.URL.Query()
	supplier, _ := strconv.ParseInt(query.Get("supplier"), 10, 64)
	after, _ := strconv.ParseInt(query.Get("after"), 10, 64)
	filter := supplierpay.AdminInvoiceFilter{SupplierOrgID: supplier, After: after, BuyerName: strings.TrimSpace(query.Get("buyer")), Status: query.Get("status"), OrderNumber: strings.TrimSpace(query.Get("order"))}
	cairo, err := time.LoadLocation("Africa/Cairo")
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	for key, destination := range map[string]**time.Time{"from": &filter.From, "to": &filter.To} {
		if raw := query.Get(key); raw != "" {
			date, err := time.ParseInLocation("2006-01-02", raw, cairo)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			if key == "to" {
				date = date.AddDate(0, 0, 1)
			}
			*destination = &date
		}
	}
	overview, err := h.supplierAdmin.Overview(r.Context(), filter)
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	next := ""
	if overview.NextAfter > 0 {
		query.Set("after", strconv.FormatInt(overview.NextAfter, 10))
		next = adminStryvePath + "?" + query.Encode()
	}
	lang, dir := resolveLocale(r)
	h.renderPage(r.Context(), w, "render admin Stryve payments", pages.AdminStryve(pages.AdminStryveData{Overview: overview, Filter: filter, From: r.URL.Query().Get("from"), To: r.URL.Query().Get("to"), NextLink: next}, lang, dir))
}

func (h *UIHandler) AdminStryveSwitch(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.adminStryveSession(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxStryveFormBytes)
	if err := r.ParseForm(); err != nil {
		http.NotFound(w, r)
		return
	}
	value := r.FormValue("enabled")
	if value != "true" && value != "false" {
		http.NotFound(w, r)
		return
	}
	if err := h.supplierAdmin.Switch(r.Context(), actor.UserID, value == "true"); err != nil {
		h.renderError(w, r, err)
		return
	}
	http.Redirect(w, r, adminStryvePath, http.StatusSeeOther)
}

func (h *UIHandler) AdminStryveSuspend(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.adminStryveSession(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxStryveFormBytes)
	if err := r.ParseForm(); err != nil {
		http.NotFound(w, r)
		return
	}
	orgID, _ := strconv.ParseInt(chi.URLParam(r, "org"), 10, 64)
	err := h.supplierAdmin.Suspend(r.Context(), supplierpay.AdminSuspension{SupplierOrgID: orgID, ActorUserID: actor.UserID, Reason: i18n.Text{"ar": r.FormValue("reason_ar"), "en": r.FormValue("reason_en")}})
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	http.Redirect(w, r, adminStryvePath, http.StatusSeeOther)
}

func (h *UIHandler) AdminStryveUnsuspend(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.adminStryveSession(w, r)
	if !ok {
		return
	}
	orgID, _ := strconv.ParseInt(chi.URLParam(r, "org"), 10, 64)
	if err := h.supplierAdmin.Unsuspend(r.Context(), orgID, actor.UserID); err != nil {
		h.renderError(w, r, err)
		return
	}
	http.Redirect(w, r, adminStryvePath, http.StatusSeeOther)
}

func (h *UIHandler) AdminStryveCheck(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.adminStryveSession(w, r)
	if !ok {
		return
	}
	invoiceID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err := h.supplierAdmin.Check(r.Context(), invoiceID, actor.UserID); err != nil {
		h.renderError(w, r, err)
		return
	}
	http.Redirect(w, r, adminStryvePath, http.StatusSeeOther)
}

func (h *UIHandler) AdminStryveClearAmountReview(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.adminStryveSession(w, r)
	if !ok {
		return
	}
	if !h.stryveForm(w, r) {
		return
	}
	invoiceID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err := h.supplierAdmin.ClearAmountReview(r.Context(), invoiceID, actor.UserID, r.PostFormValue("reason")); err != nil {
		h.renderError(w, r, err)
		return
	}
	http.Redirect(w, r, adminStryvePath, http.StatusSeeOther)
}

package ui

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
	"github.com/moqasem061-dot/dawa24/internal/ui/pages"
)

func stryveNumberPath(publicID string) string {
	return "/customer/payments/stryve/number?invoice=" + url.QueryEscape(publicID)
}

func (h *UIHandler) CustomerStryveNumber(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if h.supplierInvoices == nil || h.supplierInvoices.Numbers == nil {
		http.NotFound(w, r)
		return
	}
	publicID := r.URL.Query().Get("invoice")
	if publicID == "" {
		h.customerStryveNumberSettings(w, r)
		return
	}
	invoice, actor, ok := h.buyerStryveInvoiceID(w, r, publicID)
	if !ok {
		return
	}
	if _, err := h.supplierInvoices.PayLink(*invoice); err != nil {
		http.NotFound(w, r)
		return
	}
	lang, dir := resolveLocale(r)
	data := pages.StryveNumberPage{Action: stryveNumberPath(publicID), Back: fmt.Sprintf("/orders/%d", invoice.OrderID)}
	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			http.NotFound(w, r)
			return
		}
		answer, err := h.supplierInvoices.Numbers.Confirm(database.WithTenant(r.Context(), invoice.BuyerOrgID), invoice.Invoice, actor.UserID, r.FormValue("mobile_number"))
		if msg, ok := stryveNumberUserError(err, lang); ok {
			data.Error = msg
		} else if err != nil {
			h.renderError(w, r, err)
			return
		} else if answer.Found {
			http.Redirect(w, r, stryveGoPath(invoice.PublicID), http.StatusSeeOther)
			return
		}
		data.SignupURL = answer.SignupURL
	}
	h.renderPage(r.Context(), w, "render Stryve buyer number", pages.CustomerStryveNumber(data, lang, dir))
}

// stryveNumberUserError returns the message to show on the number page for an
// error the buyer can act on (bad number, too many checks, account not ready).
// Anything else goes through the normal error page.
func stryveNumberUserError(err error, lang string) (string, bool) {
	e, ok := apperr.As(err)
	if !ok {
		return "", false
	}
	switch e.Kind {
	case apperr.KindValidation, apperr.KindRateLimited:
		return e.LocalizedMsg(lang), true
	}
	return "", false
}

func (h *UIHandler) customerStryveNumberSettings(w http.ResponseWriter, r *http.Request) {
	actor, ok := authctx.From(r.Context())
	orgID := erpActorOrg(actor)
	if !ok || actor.IsStaff || !actor.IsBuyer() || orgID <= 0 || h.orgSvc == nil {
		http.NotFound(w, r)
		return
	}
	ctx := database.WithTenant(r.Context(), orgID)
	branches, err := h.orgSvc.ListBranches(ctx, orgID)
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	lang, dir := resolveLocale(r)
	data := pages.StryveNumberPage{Action: "/customer/payments/stryve/number", Back: walletDestFor(actor)}
	for _, branch := range branches {
		if branch != nil && (actor.BoundBranchID == nil || *actor.BoundBranchID == branch.ID) {
			data.Branches = append(data.Branches, pages.StryveNumberBranch{ID: branch.ID, Name: branch.Name.Get(i18n.Lang(lang))})
		}
	}
	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			http.NotFound(w, r)
			return
		}
		branchID, _ := strconv.ParseInt(r.FormValue("branch"), 10, 64)
		allowed := false
		for _, branch := range data.Branches {
			if branch.ID == branchID {
				allowed = true
			}
		}
		if !allowed {
			http.NotFound(w, r)
			return
		}
		err := h.supplierInvoices.Numbers.Change(ctx, supplierpay.NumberTarget{BuyerOrgID: orgID, BuyerBranchID: branchID, ActorUserID: actor.UserID}, r.FormValue("mobile_number"))
		if msg, ok := stryveNumberUserError(err, lang); ok {
			data.Error = msg
		} else if err != nil {
			h.renderError(w, r, err)
			return
		} else {
			data.Saved = true
		}
	}
	h.renderPage(ctx, w, "render Stryve number settings", pages.CustomerStryveNumber(data, lang, dir))
}

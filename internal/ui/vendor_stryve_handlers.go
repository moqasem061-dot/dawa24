package ui

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryvegate"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
	"github.com/moqasem061-dot/dawa24/internal/ui/pages"
)

// supplierPayService is what the supplier's Stryve screen needs from the
// supplierpay module. *supplierpay.ConnectionService satisfies it; tests hand in
// a stub.
type supplierPayService interface {
	Status(ctx context.Context, organizationID int64) (*supplierpay.Connection, error)
	RequiresCode(ctx context.Context, userID int64) bool
	Submit(ctx context.Context, actor supplierpay.Actor, in supplierpay.SubmitInput) (supplierpay.SubmitResult, error)
	CancelPending(ctx context.Context, actor supplierpay.Actor) error
	Toggle(ctx context.Context, actor supplierpay.Actor) (supplierpay.ConnectionStatus, error)
	Disconnect(ctx context.Context, actor supplierpay.Actor, in supplierpay.DisconnectInput) (supplierpay.DisconnectResult, error)
}

// SetSupplierPay supplies the Stryve connection service. Nil (the default)
// means the feature is off on this deployment.
func (h *UIHandler) SetSupplierPay(s *supplierpay.ConnectionService) {
	if s == nil {
		h.supplierPay = nil
		h.supplierInvoices = nil
		h.supplierAdmin = nil
		return
	}
	h.supplierPay = s
	h.supplierCallbackFlash = &callbackFlashStore{}
	h.supplierInvoices = s.Invoices
	if s.Invoices != nil {
		h.supplierAdmin = s.Invoices.Admin
	}
}

const stryvePath = "/vendor/settings/payments/stryve"

// maxStryveFormBytes bounds a connect form: three credentials of at most 256
// characters, a password and a code fit in a few kilobytes.
const maxStryveFormBytes = 16 << 10

// stryveSession reads who is acting from the signed-in session only.
func stryveSession(r *http.Request) (authctx.Actor, supplierpay.Actor, bool) {
	a, ok := authctx.From(r.Context())
	if !ok || a.UserID <= 0 {
		return authctx.Actor{}, supplierpay.Actor{}, false
	}
	org := erpActorOrg(a)
	if org <= 0 {
		return authctx.Actor{}, supplierpay.Actor{}, false
	}
	return a, supplierpay.Actor{UserID: a.UserID, OrganizationID: org}, true
}

// stryveTenantContext binds the request to the supplier's own tenant, so the
// repository queries run under row-level security for that organization.
func stryveTenantContext(r *http.Request, org int64) context.Context {
	return database.WithTenant(r.Context(), org)
}

// supplierPayMessage is the bilingual, user-safe text of an error. Anything that
// is not one of this module's own errors becomes a generic message: the real
// error goes to the log, never to the page.
func (h *UIHandler) supplierPayMessage(ctx context.Context, err error, lang string) string {
	tr := i18n.T
	if key := supplierpay.ErrorKey(err); key != "" {
		return tr(lang, key)
	}
	h.log.ErrorContext(ctx, "supplier payment settings: unexpected error", "error", err)
	return tr(lang, "supplierpay.err.generic")
}

func noStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

// VendorStryvePage renders the supplier's Stryve payment-account screen.
func (h *UIHandler) VendorStryvePage(w http.ResponseWriter, r *http.Request) {
	lang, dir := resolveLocale(r)
	actor, who, ok := stryveSession(r)
	if !ok {
		erpLoginRedirect(w, r)
		return
	}
	ctx := stryveTenantContext(r, who.OrganizationID)
	conn, err := h.supplierPay.Status(ctx, who.OrganizationID)
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	data := pages.VendorStryveData{
		Available:  stryvegate.Enabled(r.Context()),
		Connection: stryveView(conn, lang),
		NeedsCode:  h.supplierPay.RequiresCode(ctx, actor.UserID),
	}
	if settings, ok := h.supplierPay.(supplierCallbackSettings); ok {
		data.CallbackConfigured, err = settings.CallbackConfigured(ctx, who.OrganizationID)
		if err != nil {
			h.renderError(w, r, err)
			return
		}
		data.CallbackURL = h.takeCallbackFlash(w, r, who)
	}
	data.NoticeKind, data.NoticeMessage = noticeFrom(r)
	noStore(w)
	h.renderPage(r.Context(), w, "render stryve settings page", pages.VendorStryveSettingsPage(data, lang, dir))
}

// stryveView turns the connection into the localized values the page shows.
func stryveView(c *supplierpay.Connection, lang string) *pages.StryveConnectionView {
	if c == nil {
		return nil
	}
	tr := i18n.T
	never := tr(lang, "supplierpay.ui.never")
	v := &pages.StryveConnectionView{
		Status:       string(c.Status),
		Suspended:    c.Suspended(),
		Hint:         c.ClientIDHint,
		ConnectedAt:  stryveTime(&c.ConnectedAt, never),
		LastOK:       stryveTime(c.LastOKAt, never),
		OpenInvoices: c.OpenInvoices,
	}
	if c.Suspended() {
		v.SuspensionReason = c.SuspensionReason[lang]
		if v.SuspensionReason == "" {
			v.SuspensionReason = c.SuspensionReason["ar"]
		}
	}
	if c.LastErrorAt != nil && (c.LastOKAt == nil || c.LastErrorAt.After(*c.LastOKAt)) {
		v.LastProblem = stryveProblem(lang, c.LastErrorCode)
	}
	if c.HasPending() && c.PendingEffectiveAt != nil {
		v.HasPending = true
		v.PendingHint = c.PendingHint
		v.PendingAt = stryveTime(c.PendingEffectiveAt, never)
	}
	return v
}

func stryveProblem(lang, code string) string {
	tr := i18n.T
	switch code {
	case "signature_rejected", "credentials_rejected", "stryve_unavailable", "rate_limited", "unexpected_response":
		return tr(lang, "supplierpay.ui.problem."+code)
	}
	return tr(lang, "supplierpay.ui.problem.other")
}

func stryveTime(t *time.Time, fallback string) string {
	if t == nil || t.IsZero() {
		return fallback
	}
	loc, err := time.LoadLocation("Africa/Cairo")
	if err != nil {
		loc = time.UTC
	}
	return t.In(loc).Format("2006-01-02 15:04")
}

// stryveStepUp reads the confirmation fields of a form.
func stryveStepUp(r *http.Request) supplierpay.StepUp {
	return supplierpay.StepUp{
		CurrentPassword: r.PostFormValue("current_password"),
		TOTPCode:        strings.TrimSpace(r.PostFormValue("totp_code")),
	}
}

// stryveForm limits and parses a POST body. It returns false after answering.
func (h *UIHandler) stryveForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxStryveFormBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return false
	}
	return true
}

// stryveDone redirects back to the screen with a bilingual notice. The notice
// text is fixed translated copy: no value the user typed, no Stryve text.
func (h *UIHandler) stryveDone(w http.ResponseWriter, r *http.Request, kind, message string) {
	noStore(w)
	h.redirectWithNotice(w, r, stryvePath, kind, message)
}

// stryveUnavailable refuses a change while the platform switch is off.
func (h *UIHandler) stryveUnavailable(w http.ResponseWriter, r *http.Request, lang string) bool {
	if stryvegate.Enabled(r.Context()) {
		return false
	}
	tr := i18n.T
	h.stryveDone(w, r, "error", tr(lang, "supplierpay.err.not_available"))
	return true
}

// VendorStryveSubmit connects or replaces the supplier's Stryve account.
func (h *UIHandler) VendorStryveSubmit(w http.ResponseWriter, r *http.Request) {
	lang, _ := resolveLocale(r)
	_, who, ok := stryveSession(r)
	if !ok {
		erpLoginRedirect(w, r)
		return
	}
	if h.stryveUnavailable(w, r, lang) || !h.stryveForm(w, r) {
		return
	}
	res, err := h.supplierPay.Submit(stryveTenantContext(r, who.OrganizationID), who, supplierpay.SubmitInput{
		Credentials: supplierpay.PlainCredentials{
			ClientID:     r.PostFormValue("client_id"),
			ClientSecret: r.PostFormValue("client_secret"),
			SigningKey:   r.PostFormValue("signing_key"),
		},
		StepUp: stryveStepUp(r),
	})
	if err != nil {
		h.stryveDone(w, r, "error", h.supplierPayMessage(r.Context(), err, lang))
		return
	}
	tr := i18n.T
	if res.Kind == supplierpay.SubmitReplaceRequested && res.EffectiveAt != nil {
		h.stryveDone(w, r, "success", tr(lang, "supplierpay.ui.flash.replace_requested", stryveTime(res.EffectiveAt, "")))
		return
	}
	h.stryveDone(w, r, "success", tr(lang, "supplierpay.ui.flash.connected"))
}

// VendorStryveCancelPending cancels a replacement that is waiting.
func (h *UIHandler) VendorStryveCancelPending(w http.ResponseWriter, r *http.Request) {
	lang, _ := resolveLocale(r)
	_, who, ok := stryveSession(r)
	if !ok {
		erpLoginRedirect(w, r)
		return
	}
	// Cancelling only keeps the current destination, so it is allowed even
	// while the platform switch is off.
	if err := h.supplierPay.CancelPending(stryveTenantContext(r, who.OrganizationID), who); err != nil {
		h.stryveDone(w, r, "error", h.supplierPayMessage(r.Context(), err, lang))
		return
	}
	tr := i18n.T
	h.stryveDone(w, r, "success", tr(lang, "supplierpay.ui.flash.pending_cancelled"))
}

// VendorStryveToggle switches the connection on or off.
func (h *UIHandler) VendorStryveToggle(w http.ResponseWriter, r *http.Request) {
	lang, _ := resolveLocale(r)
	_, who, ok := stryveSession(r)
	if !ok {
		erpLoginRedirect(w, r)
		return
	}
	if h.stryveUnavailable(w, r, lang) {
		return
	}
	to, err := h.supplierPay.Toggle(stryveTenantContext(r, who.OrganizationID), who)
	if err != nil {
		h.stryveDone(w, r, "error", h.supplierPayMessage(r.Context(), err, lang))
		return
	}
	tr := i18n.T
	key := "supplierpay.ui.flash.switched_off"
	if to == supplierpay.ConnActive {
		key = "supplierpay.ui.flash.switched_on"
	}
	h.stryveDone(w, r, "success", tr(lang, key))
}

// VendorStryveDisconnect disconnects the supplier's Stryve account.
func (h *UIHandler) VendorStryveDisconnect(w http.ResponseWriter, r *http.Request) {
	lang, _ := resolveLocale(r)
	_, who, ok := stryveSession(r)
	if !ok {
		erpLoginRedirect(w, r)
		return
	}
	if h.stryveUnavailable(w, r, lang) || !h.stryveForm(w, r) {
		return
	}
	tr := i18n.T
	if r.PostFormValue("confirm") != "1" {
		h.stryveDone(w, r, "error", tr(lang, "supplierpay.ui.confirm_required"))
		return
	}
	_, err := h.supplierPay.Disconnect(stryveTenantContext(r, who.OrganizationID), who, supplierpay.DisconnectInput{
		StepUp:       stryveStepUp(r),
		CancelUnpaid: r.PostFormValue("cancel_unpaid") == "1",
	})
	if err != nil {
		h.stryveDone(w, r, "error", h.supplierPayMessage(r.Context(), err, lang))
		return
	}
	h.stryveDone(w, r, "success", tr(lang, "supplierpay.ui.flash.disconnected"))
}

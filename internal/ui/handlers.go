package ui

import (
	"context"
	"log/slog"

	"github.com/go-chi/chi/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/assistant"
	"github.com/moqasem061-dot/dawa24/internal/modules/attachments"
	"github.com/moqasem061-dot/dawa24/internal/modules/billing"
	"github.com/moqasem061-dot/dawa24/internal/modules/catalog"
	"github.com/moqasem061-dot/dawa24/internal/modules/chat"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	"github.com/moqasem061-dot/dawa24/internal/modules/compare"
	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	"github.com/moqasem061-dot/dawa24/internal/modules/hr"
	"github.com/moqasem061-dot/dawa24/internal/modules/identity"
	"github.com/moqasem061-dot/dawa24/internal/modules/ingest"
	"github.com/moqasem061-dot/dawa24/internal/modules/inventory"
	"github.com/moqasem061-dot/dawa24/internal/modules/notifications"
	"github.com/moqasem061-dot/dawa24/internal/modules/org"
	platformadmin "github.com/moqasem061-dot/dawa24/internal/modules/platform_admin"
	"github.com/moqasem061-dot/dawa24/internal/modules/promo"
	"github.com/moqasem061-dot/dawa24/internal/modules/smartorder"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/modules/telegram"
	"github.com/moqasem061-dot/dawa24/internal/modules/whatsapp"
	"github.com/moqasem061-dot/dawa24/internal/modules/workflow"
	"github.com/moqasem061-dot/dawa24/internal/platform/aiusage"
	"github.com/moqasem061-dot/dawa24/internal/platform/antiscrape"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/gateway"
	"github.com/moqasem061-dot/dawa24/internal/platform/httpx"
	"github.com/moqasem061-dot/dawa24/internal/platform/importrun"
	"github.com/moqasem061-dot/dawa24/internal/platform/mailer"
	"github.com/moqasem061-dot/dawa24/internal/platform/pagecontrol"
	"github.com/moqasem061-dot/dawa24/internal/platform/progress"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
	"github.com/moqasem061-dot/dawa24/internal/platform/rbac"
	"github.com/moqasem061-dot/dawa24/internal/platform/storage"
	"github.com/moqasem061-dot/dawa24/internal/platform/telegramgateway"
	"github.com/moqasem061-dot/dawa24/internal/platform/turnstile"
	"github.com/moqasem061-dot/dawa24/internal/shared/matchflow"
)

// UIHandler serves server-rendered HTML pages via Templ.
type UIHandler struct {
	erpSvc            *erp.Service
	supplierPay       supplierPayService
	supplierInvoices  *supplierpay.InvoiceService
	supplierAdmin     *supplierpay.AdminService
	catSvc            *catalog.Service
	orgSvc            *org.Service
	ingSvc            *ingest.Service
	commSvc           *commerce.Service
	invSvc            *inventory.Service
	idSvc             *identity.Service
	notifSvc          *notifications.Service
	promoSvc          *promo.Service
	adminSvc          *platformadmin.Service
	billSvc           *billing.Service
	compareSvc        *compare.Service
	chatSvc           *chat.Service
	assistantRepo     assistant.Repository
	wfSvc             *workflow.Service
	coverageSvc       *workflow.CoverageService
	hrSvc             *hr.Service
	attSvc            *attachments.Service
	storage           *storage.Client
	aiClient          gateway.Client
	gatewayKeys       GatewayKeyCache
	tenantKeys        TenantGatewayKeys
	aiUsage           aiusage.Repository
	trustedProxyHops  int
	secureCookie      bool
	baseURL           string
	sessionCookieName string
	log               *slog.Logger

	// resolver answers "what may this caller do", reading the database rather
	// than trusting the permission list stamped into the session at login.
	resolver *rbac.Resolver

	// telegram links a user's Telegram account for the assistant and
	// notifications. Nil when the bot is not configured.
	telegram *telegram.Service

	// tgGatewayClient sends phone verification OTP messages via Telegram Gateway (https://gatewayapi.telegram.org).
	tgGatewayClient          telegramgateway.Client
	tgLimiter                *telegramgateway.OTPRateLimiter
	sessionSecret            string
	turnstile                turnstile.Client
	requireEmailVerification bool
	requirePhoneVerification bool

	// whatsapp links a user's WhatsApp number for the assistant and
	// notifications. Nil when the business number is not configured.
	whatsapp *whatsapp.Service

	// pageControl is the store behind the /admin/system-pages screen. Nil when
	// the feature is not wired; the screen then reports itself unavailable.
	pageControl *pagecontrol.Store

	// scrape meters the signed-out pages that publish marketplace data. Nil is
	// a passthrough, which is what a test harness gets: the guard is a property
	// of the deployment, not of the routing table, and a nil one must not
	// change which routes exist.
	scrape *antiscrape.Guard

	// guestMaxPage and guestMaxPageSize bound how deep into a public listing a
	// caller who has not signed in may page. Zero means unbounded, which is
	// what a test harness gets.
	guestMaxPage     int
	guestMaxPageSize int

	// roleSeeder provisions a company's starter roles. A function rather than
	// the rbac package plus a database handle, so the UI keeps no database
	// dependency of its own and a test can hand it a no-op.
	roleSeeder RoleSeederFunc

	// Smart ordering (specs/001-smart-ordering-system). Optional: when the
	// service is nil the wizard reports itself unavailable rather than panicking,
	// which keeps the rest of the customer surface working if it is not wired.
	smartOrderSvc       *smartorder.Service
	smartOrderEnqueue   SmartOrderEnqueueFunc
	smartOrderFinalizer *smartorder.Finalizer
	smartOrderStale     *smartOrderStaleStore

	// limiter provides IP rate limiting on sensitive public endpoints (e.g. login/register).
	limiter               *httpx.Limiter
	supplierCallbackFlash *callbackFlashStore

	// matchEnhancer is the AI matching stage the saving-list import runs.
	//
	// Optional, like every other AI path here: unset, the import runs its
	// deterministic tiers and reports what they settled. A pharmacy must be
	// able to build its list when the Gateway is down (AGENTS.md R3).
	matchEnhancer matchflow.Enhancer
	// matchMemory is the shared decision cache. Nil is allowed and simply means
	// every question is paid for again.
	matchMemory matchflow.Memory

	// Unified durable import runs (Task 18).
	importRunRepo       importrun.Repository
	importStageEnqueue  ImportStageEnqueueFunc
	importCommitEnqueue ImportCommitEnqueueFunc
	// progressHub fans an import's live progress out to the screens watching
	// it. Nil is allowed and means the stream endpoint reports itself
	// unavailable, which the browser handles by polling — the behaviour every
	// bar had before the stream existed.
	progressHub *progress.Hub

	// notificationEnqueue hands notification delivery jobs to the background worker.
	// When nil (such as in tests), notifications are dispatched directly to notifSvc.
	notificationEnqueue NotificationEnqueueFunc

	// docScanEnqueue hands document security scan jobs to the background worker.
	docScanEnqueue DocScanEnqueueFunc

	// mailer delivers transactional emails, and emailOTP handles verification codes.
	mailer   mailer.Mailer
	emailOTP *mailer.OTPEngine
}

// NotificationEnqueueFunc hands an asynchronous notification delivery job to the background worker.
type NotificationEnqueueFunc func(ctx context.Context, args queue.NotificationDeliverArgs) error

// ImportStageEnqueueFunc hands a prepared import run to the background worker.
type ImportStageEnqueueFunc func(ctx context.Context, runID, orgID int64) error

// ImportCommitEnqueueFunc hands a ready import run to the background commit worker.
type ImportCommitEnqueueFunc func(ctx context.Context, runID, orgID int64) error

// RoleSeederFunc provisions the starter roles for one company.
type RoleSeederFunc func(ctx context.Context, orgID int64, orgType string) error

// SmartOrderEnqueueFunc hands a prepared run to the background worker.
//
// A function rather than the queue client itself: the UI has no business knowing
// what a River job is, and a test can hand it a closure.
type SmartOrderEnqueueFunc func(ctx context.Context, runID, orgID int64) error

// GatewayKeyCache is the admin panel's provisioned Gateway credential, which
// has to be dropped when an operator changes the credentials it was issued
// from. It is an interface so the UI does not depend on the composition root.
type GatewayKeyCache interface {
	Invalidate()
}

// TenantGatewayKeys resolves the Gateway credential one منشأة spends against,
// provisioning the organisation's Gateway account on first use.
//
// The UI used to provision inline — read the org, read its plan, mint a key —
// in two separate places, and minting a key revokes the previous one, so two
// screens doing it at once left the tenant with a dead credential. It is a port
// so the UI depends on the capability rather than on the composition root that
// owns the cache and the per-organisation lock.
type TenantGatewayKeys interface {
	// Key returns the organisation's virtual key, or "" when none can be had.
	Key(ctx context.Context, orgID int64) string
	// SyncPlan moves the organisation onto the Gateway plan its current
	// subscription entitles it to.
	SyncPlan(ctx context.Context, orgID int64) error
}

// SetLimiter attaches an optional rate limiter for sensitive public endpoints.
func (h *UIHandler) SetLimiter(l *httpx.Limiter) { h.limiter = l }

// RegisterCustomerRoutes mounts the customer (صيدلية) surface. The plan's
// reported bug lived here: a pharmacy account could previously open every
// /vendor/* page because nothing stopped the vendor screen rendering. The
// group is gated by RequireCustomer — a vendor who spells /customer/* gets the
// same 404 as a stranger (the URL space does not exist for them).
func (h *UIHandler) RegisterCustomerRoutes(r chi.Router) {
	// The route table lives in customer_routes.go, grouped by the permission
	// that gates it. This function stays here because test/route_audience_test.go
	// checks that every audience registrar is declared in this file and mounted
	// behind the right gates in cmd/server/routes.go.
	h.registerCustomerRoutes(r)
}

// RegisterBuyingRoutes mounts the surface a pharmacy and a supplier share when
// they buy, gated by RequireBuyer.
func (h *UIHandler) RegisterBuyingRoutes(r chi.Router) {
	// The table lives in buying_routes.go; this shim is here because
	// test/route_audience_test.go checks that every audience registrar is
	// declared in this file and mounted behind the right gates in
	// cmd/server/routes.go.
	h.registerBuyingRoutes(r)
}

// RegisterVendorRoutes mounts the vendor (مورّد) surface, gated by
// RequireVendor.
func (h *UIHandler) RegisterVendorRoutes(r chi.Router) {
	// See vendor_routes.go for the table; the same reasoning as
	// RegisterCustomerRoutes applies to why this shim is here.
	h.registerVendorRoutes(r)
}

// RegisterAdminRoutes mounts the platform staff surface, gated by RequireStaff
// and per-page granular permission gates (RequirePagePermission).
func (h *UIHandler) RegisterAdminRoutes(r chi.Router) {
	// Dashboard is reachable by any authenticated platform staff member.
	r.Get("/admin/dashboard", h.AdminDashboardPage)
	r.Get("/admin/gallery", h.AdminComponentGalleryPage)

	// Modular Area Routes with granular permission gates
	h.registerAdminCatalogRoutes(r)
	h.registerAdminMatchingRoutes(r)
	h.registerAdminOrgRoutes(r)
	h.registerAdminIdentityRoutes(r)
	h.registerAdminCommerceRoutes(r)
	h.registerAdminPlatformRoutes(r)
	h.registerAdminPageControlRoutes(r)
	h.registerAdminStryveRoutes(r)
}

// RegisterPreApprovalRoutes mounts Tier A shared routes accessible by authenticated
// callers prior to organization approval: onboarding status, document submission,
// basic profile/password security, issue reporting, and logout.
func (h *UIHandler) RegisterPreApprovalRoutes(r chi.Router) {
	if h.supplierInvoices != nil {
		r.Get("/payments/stryve/return/{token}", h.CustomerStryveReturn)
	}
	r.Get("/onboarding/pending", h.OnboardingPendingPage)

	// The password form for a member who must change an administrator-set
	// password. No permission is asked for; see AccountPasswordPage.
	r.Get("/account/password", h.AccountPasswordPage)

	// Documents (Rebuild V2 §4.2) - accessible by both pending and approved orgs
	r.Get("/documents", h.OrganizationDocumentsPage)
	r.Get("/documents/{id}/view", h.DocumentViewHandler)
	r.Get("/documents/{id}/download", h.DocumentDownloadHandler)
	r.Post("/documents/upload", h.OrganizationDocumentsUploadSubmit)
	r.Post("/documents/delete", h.OrganizationDocumentDeleteSubmit)

	// Issue reporting
	r.Get("/report-issue", h.CustomerReportIssuePage)
	r.Post("/report-issue", h.CustomerReportIssueSubmit)

	// Notifications Center & Bell Partials (Accessible by both pending and approved orgs)
	r.Get("/notifications", h.NotificationsPage)
	r.Get("/notifications/dropdown", h.NotificationsDropdownPartial)
	r.Get("/notifications/unread-badge", h.NotificationsUnreadBadgePartial)
	r.Get("/notifications/{id}/open", h.NotificationOpenRedirect)
	r.Post("/notifications/{id}/read", h.MarkNotificationReadSubmit)
	r.Post("/notifications/read-all", h.NotificationsReadAllSubmit)

	// Account settings, for the caller's own account (including verification, security, preferences, telegram, whatsapp).
	h.registerPreApprovalSettingsRoutes(r)
}

// RegisterApprovedSharedRoutes mounts Tier B shared routes restricted to approved
// organizations (authctx.RequireApproved mounted): wallet, invoices, messaging,
// notifications, employees, org member management, payment methods, sessions, settings.
func (h *UIHandler) RegisterApprovedSharedRoutes(r chi.Router) {
	r.Get("/components/capsule-assistant", h.CapsuleAssistantPanel)
	r.Get("/org/switch/{id}", h.OrgSwitchSubmit)
	r.Get("/imports/{id}/progress", h.ImportProgressJSON)
	r.Get("/imports/{id}/stream", h.ImportProgressStream)

	// Settings (Approved only)
	r.Get("/settings/payment-methods", redirectToSettingsTab("payments"))
	// /settings/employees was a third employee CRUD over the same org.members
	// rows, with its own create form, its own delete (which took a user id
	// where the others took a member id) and its own branch-manager assignment.
	// Three screens for one thing is how the three drifted apart. The team page
	// is the one that survives; this redirects rather than 404s so anyone
	// holding a bookmark lands somewhere useful.
	r.Get("/settings/employees", h.SettingsEmployeesRedirect)

	// Branch management lives at /customer/branches and /vendor/branches. The
	// settings page used to carry a third, lower-quality write path that even
	// invented branch codes when the form omitted one (PLAN_V7 Task 2.2). What
	// is left of it assigns a manager, which is a branch edit and takes the
	// branch-edit grant.
	r.Group(func(g chi.Router) {
		g.Use(authctx.RequireCapability(rbac.BranchUpdate))
		g.Post("/settings/branches/{id}/manager", h.SettingsBranchManagerAssignSubmit)
	})
	// The payment-method writes live on the wallet screens, behind
	// pharmacy.wallet.manage / vendor.wallet.manage. These paths stayed
	// reachable by any approved member because this tier has no permission gate
	// of its own, so they redirect rather than accept a write.
	r.Post("/settings/payment-methods", h.PaymentMethodsRedirect)
	r.Post("/settings/payment-methods/{id}/edit", h.PaymentMethodsRedirect)
	r.Post("/settings/payment-methods/{id}/default", h.PaymentMethodsRedirect)
	r.Post("/settings/payment-methods/{id}/delete", h.PaymentMethodsRedirect)

	// The wallet and the invoices.
	//
	// Both dashboards reach these at an unprefixed URL, and until now neither
	// gate applied: /customer/wallet/deposit required pharmacy.wallet.manage
	// while /wallet/deposit, the same handler moving the same money, required
	// only membership of an approved company. Any employee could deposit,
	// withdraw and edit a pending deposit. The capability names the page once
	// and resolves to whichever key the caller's own dashboard grants it under.
	// /wallet itself is a 301 to whichever dashboard's wallet the caller
	// belongs to, and that destination carries the gate. Gating the redirect
	// as well would only stop a member without the grant from being told where
	// the page they cannot open lives — and would refuse platform staff, who
	// have no tenant wallet and are simply sent home.
	r.Get("/wallet", h.WalletPage)
	r.Group(func(g chi.Router) {
		g.Use(authctx.RequireCapability(rbac.WalletManage))
		g.Post("/wallet/deposit", h.WalletDepositSubmit)
		g.Post("/wallet/deposit/{id}/edit", h.WalletDepositEditSubmit)
		g.Post("/wallet/withdraw", h.WalletWithdrawSubmit)
	})
	r.Group(func(g chi.Router) {
		g.Use(authctx.RequireCapability(rbac.InvoiceView))
		g.Get("/invoices", h.InvoicesPage)
		g.Post("/invoices/new", h.VendorInvoiceCreateSubmit)
		// Recording a payment marks the invoice paid: the issuing vendor's
		// wallet-level authority, not the view grant a pharmacy also holds.
		g.With(authctx.RequireCapability(rbac.WalletManage)).Post("/invoices/payments/record", h.VendorRecordPaymentSubmit)
	})
	// The invoice documents. Staff reach them from the order and invoice pages
	// they administer; every handler checks access to the specific order or
	// invoice (actorMayViewOrder / actorMayViewInvoice).
	r.Group(func(g chi.Router) {
		g.Use(authctx.RequireCapabilityOrStaff(rbac.InvoiceView))
		g.Get("/invoices/{id}/print", h.InvoicePrintPage)
		g.Get("/invoices/{id}/excel", h.InvoiceExportExcel)
		g.Get("/invoices/{id}/word", h.InvoiceExportWord)
		g.Get("/orders/{id}/invoice/print", h.OrderInvoicePrintPage)
		g.Get("/orders/{id}/invoice/excel", h.OrderInvoiceExportExcel)
		g.Get("/orders/{id}/invoice/word", h.OrderInvoiceExportWord)
	})

	// Messages and requests are correspondence, not a company screen: neither
	// dashboard declares a permission for them and neither sidebar links to
	// them, so there is no key to gate on and inventing one here would create
	// a grant no role editor offers. The handlers scope every read to the
	// caller's own organization.
	r.Get("/messages", h.MessagesPage)
	r.Get("/messages/{id}", h.MessagesConversationPage)
	r.Get("/requests", h.RequestsPage)
	r.Post("/messages/{id}/send", h.MessagesSendSubmit)
	r.Post("/requests", h.RequestCreateSubmit)

	// Reveal of one sensitive value (plan.md S8). Staff and supplier grants differ
	// per kind, so there is no route-level gate: RevealSubmit checks the kind's
	// permission itself, and every refusal writes its audit row. A route gate here
	// would refuse without that row.
	r.Post("/reveal", h.RevealSubmit)
}

// SetERP supplies the ERP integration service.
func (h *UIHandler) SetERP(s *erp.Service) { h.erpSvc = s }

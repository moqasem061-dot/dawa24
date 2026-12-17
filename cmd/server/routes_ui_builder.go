package main

import (
	"context"
	"log/slog"

	"github.com/moqasem061-dot/dawa24/internal/composition/supplierpayports"

	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/aicapabilities"
	assistantPostgres "github.com/moqasem061-dot/dawa24/internal/modules/assistant/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/attachments"
	"github.com/moqasem061-dot/dawa24/internal/modules/billing"
	billingPostgres "github.com/moqasem061-dot/dawa24/internal/modules/billing/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/catalog"
	cataloggw "github.com/moqasem061-dot/dawa24/internal/modules/catalog/gateway"
	catalogPostgres "github.com/moqasem061-dot/dawa24/internal/modules/catalog/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/chat"
	chatPostgres "github.com/moqasem061-dot/dawa24/internal/modules/chat/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	commercePostgres "github.com/moqasem061-dot/dawa24/internal/modules/commerce/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/compare"
	comparePostgres "github.com/moqasem061-dot/dawa24/internal/modules/compare/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/hr"
	hrPostgres "github.com/moqasem061-dot/dawa24/internal/modules/hr/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/identity"
	"github.com/moqasem061-dot/dawa24/internal/modules/ingest"
	ingestPostgres "github.com/moqasem061-dot/dawa24/internal/modules/ingest/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/inventory"
	inventoryPostgres "github.com/moqasem061-dot/dawa24/internal/modules/inventory/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/notifications"
	notificationsPostgres "github.com/moqasem061-dot/dawa24/internal/modules/notifications/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/org"
	orgPostgres "github.com/moqasem061-dot/dawa24/internal/modules/org/postgres"
	platformadmin "github.com/moqasem061-dot/dawa24/internal/modules/platform_admin"
	platformadminPostgres "github.com/moqasem061-dot/dawa24/internal/modules/platform_admin/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/promo"
	promoPostgres "github.com/moqasem061-dot/dawa24/internal/modules/promo/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/workflow"
	workflowPostgres "github.com/moqasem061-dot/dawa24/internal/modules/workflow/postgres"
	aiusagePostgres "github.com/moqasem061-dot/dawa24/internal/platform/aiusage/postgres"
	"github.com/moqasem061-dot/dawa24/internal/platform/antiscrape"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/config"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/gateway"
	"github.com/moqasem061-dot/dawa24/internal/platform/mailer"
	"github.com/moqasem061-dot/dawa24/internal/platform/pagecontrol"
	"github.com/moqasem061-dot/dawa24/internal/platform/progress"
	"github.com/moqasem061-dot/dawa24/internal/platform/rbac"
	"github.com/moqasem061-dot/dawa24/internal/platform/storage"
	"github.com/moqasem061-dot/dawa24/internal/platform/telegramgateway"
	"github.com/moqasem061-dot/dawa24/internal/platform/turnstile"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
	"github.com/moqasem061-dot/dawa24/internal/ui"
	"github.com/redis/go-redis/v9"
)

func buildUIHandler(
	cfg *config.Config,
	log *slog.Logger,
	deps *dependencies,
	db *database.DB,
	idSvc *identity.Service,
	attachSvc *attachments.Service,
	docsGate func(ctx context.Context, orgID int64, orgType string) error,
	tenantKeys *tenantKeyProvisioner,
	adminKeys *adminKeyProvisioner,
	storageClient *storage.Client,
	ai gateway.Client,
	permissions *rbac.Resolver,
) *ui.UIHandler {
	catRepoUI := catalogPostgres.NewRepository(db)
	orgRepoUI := orgPostgres.NewRepository(db)
	ingRepoUI := ingestPostgres.NewRepository(db)
	commRepoUI := commercePostgres.NewRepository(db).WithWalletRefunder(billingPostgres.NewRepository(db)).WithWalletPayer(billingPostgres.NewRepository(db)).WithShipmentAcceptedHook(supplierPayAcceptance(cfg, db, log)).WithShipmentChangedHook(supplierPayShipmentChanges(cfg, db, log)).WithIntegratedPaymentSync(supplierpayports.OrderPaymentSync(db))
	invRepoUI := inventoryPostgres.NewRepository(db)
	notifRepoUI := notificationsPostgres.NewRepository(db)
	promoRepoUI := promoPostgres.NewRepository(db)
	adminRepoUI := platformadminPostgres.NewRepository(db).WithSQLConsole(deps.SQLConsoleHandle())
	billRepoUI := billingPostgres.NewRepository(db).WithShipmentSettlement(supplierpayports.ManualShipmentSettlement(db))
	chatRepoUI := chatPostgres.NewRepository(db)
	wfRepoUI := workflowPostgres.NewRepository(db)
	hrRepoUI := hrPostgres.NewRepository(db)

	orgSvcUI := org.NewService(orgRepoUI, log)

	// Live progress, established before the import stores are wired because
	// each of them is decorated with it.
	//
	// One hub per process, fed locally by whatever is doing the work and across
	// processes by Redis. Every import store below publishes through it, so a
	// screen watching a run is written to when a number moves instead of asking
	// twice a second for one that has not.
	progressHub := progress.NewHub()
	// The Redis handle is passed as a RESOLVER, not a client: this runs before
	// Redis has been dialled, so a client read here would be nil for the life of
	// the process and every cross-process message would vanish silently.
	redisFor := func() *redis.Client { return redisHandle(deps) }
	uiProgress := progress.NewPublisher(redisFor, progressHub, log)
	go progress.Bridge(deps.Context(), redisFor, progressHub, log)

	instGate := catalog.InstitutionalGateFunc(func(ctx context.Context, userID int64, mode int) ([]int64, error) {
		return orgSvcUI.AllowedWorkIDs(ctx, userID, org.InstitutionalFilterMode(mode))
	})

	catSvcUI := catalog.NewService(catRepoUI, log)
	catSvcUI.SetInstitutionalGate(instGate)
	// The staged catalogue import: the admin reviews a parsed file before any of
	// it is written. Without a store the wizard reports itself unavailable
	// rather than falling back to writing blind.
	catSvcUI.SetImportStore(catalog.WithProgressNotifications(catRepoUI, uiProgress))
	// The row is written once per phase; the bar is fed every batch.
	catSvcUI.SetProgressNotifier(func(publicID string, p catalog.ImportProgress) {
		uiProgress.Publish(context.Background(), progress.Snapshot{
			ID:      publicID,
			Percent: p.Percent(),
			Message: p.Message,
			Current: p.Current,
			Total:   p.Total,
			// The phase, not the session status: the per-phase write publishes
			// the phase too, and the page moves its step list on it. Ticks that
			// said only "processing" left the steps frozen on whichever phase
			// the page was rendered in while the bar named a later one.
			State: string(p.Phase),
		})
	})
	if cacheHandle := deps.CacheHandle(); cacheHandle != nil {
		catSvcUI.SetCache(cacheHandle)
	}
	if deps.Matching() != nil {
		catSvcUI.SetMatchingService(deps.Matching())
	}

	commSvcUI := commerce.NewService(commRepoUI, log)
	commSvcUI.SetRequiredDocsChecker(docsGate)
	// §1.2 availability gate: stock, supplier approval, branch ownership and
	// weekly coverage are checked in one place for every buying surface.
	// Composed here because commerce must not import catalog/org/workflow.
	uiAvailability := newAvailabilityProbe(
		catalog.NewService(catRepoUI, log),
		org.NewService(orgRepoUI, log),
		workflow.NewCoverageService(db),
		inventory.NewService(invRepoUI, log),
	)
	commSvcUI.SetAvailabilityProbe(uiAvailability)

	promoSvcUI := promo.NewService(promoRepoUI, log)
	promoSvcUI.SetRequiredDocsChecker(docsGate)
	// Wallet debiter for UI-driven sponsorship purchases.
	billSvcUIForPromo := billing.NewService(billRepoUI, log)
	promoSvcUI.SetWalletDebiter(func(ctx context.Context, tx pgx.Tx, orgID int64, amount money.Amount, description string) (*int64, error) {
		uid, _ := authctx.UserID(ctx)
		if uid <= 0 {
			return nil, apperr.Validation("auth.required", i18n.TDefault("w4_cmd.w4str_263_263"), nil)
		}
		wallet, err := billSvcUIForPromo.GetWallet(ctx, uid, "EGP")
		if err != nil {
			return nil, err
		}
		if wallet.Available().Minor() < amount.Minor() {
			return nil, apperr.Conflict("wallet.insufficient_funds", i18n.TDefault("w4_cmd.w4str_264_264"))
		}
		txID, err := billRepoUI.WithdrawInTx(ctx, tx, uid, amount, "sponsorship_package", nil, description)
		if err != nil {
			return nil, err
		}
		return &txID, nil
	})

	wfSvcUI := workflow.NewService(wfRepoUI, log)
	wfSvcUI.SetInstitutionalGate(workflow.InstitutionalGateFunc(func(ctx context.Context, userID int64, mode int) ([]int64, error) {
		return orgSvcUI.AllowedWorkIDs(ctx, userID, org.InstitutionalFilterMode(mode))
	}))

	invSvcUI := inventory.NewService(invRepoUI, log)

	ingSvcUI := ingest.NewService(ingRepoUI, log)
	if storageClient != nil {
		ingSvcUI.SetStorage(storageClient)
	}
	// The rebuilt vendor catalogue import. All three ports are required for the
	// screen to be offered: without the store there is nowhere to hold a review,
	// and without the catalogue there is nothing to match against. Wiring them
	// here keeps the module free of the composition root.
	ingSvcUI.SetImportStore(ingest.WithProgressNotifications(ingRepoUI, uiProgress))
	// The decision memory the AI stage reads before it asks anything, and writes
	// what it accepted into afterwards. Read from the legacy cache (which the
	// ETL still fills and the backfill CLI migrates); written to
	// catalog.match_knowledge, the only writable memory since US8 T114. Sharing
	// one key space is the point: an answer bought by the vendor import, the
	// smart order or the saving list is free to the others.
	ingSvcUI.SetMatchMemory(newIngestDecisionMemory(ingRepoUI, deps.Matching(), log))
	// The same cache, in the shared vocabulary, for the two import paths that
	// had none: the saving-list import and the administrator's master-catalogue
	// import. Four tools, one table, one key — an answer bought by any of them
	// is free to the other three.
	sharedMatchMemory := newMatchMemory(ingRepoUI, deps.Matching())
	catSvcUI.SetMatchMemory(sharedMatchMemory)
	ingSvcUI.SetCatalogPort(ingestCatalogPort{catSvcUI})
	ingSvcUI.SetInventoryPort(ingestInventoryPort{invSvcUI})
	ingSvcUI.SetMatcher(ingestMatcherPort{svc: newMatchingService(db)})

	// A subscription bought or assigned here has to move the tenant's AI quota
	// with it, which is what the sync port does. Without it an upgrade changed
	// the invoice and nothing else.
	billSvcUI := billing.NewService(billRepoUI, log)
	billSvcUI.SetAIPlanSync(tenantKeys)

	uiHandler := ui.NewUIHandler(
		catSvcUI,
		orgSvcUI,
		ingSvcUI,
		commSvcUI,
		invSvcUI,
		idSvc,
		notifications.NewService(notifRepoUI, log),
		promoSvcUI,
		platformadmin.NewService(adminRepoUI, log),
		billSvcUI,
		chat.NewService(chatRepoUI, log),
		wfSvcUI,
		hr.NewService(hrRepoUI, log),
		attachSvc,
		log,
	)
	// Every order the UI's commerce service commits — checkout page, Capsule,
	// negotiation, Smart Ordering from the wizard — is announced from here.
	commSvcUI.OnOrderPlaced(uiHandler.AnnounceOrderPlaced)
	uiHandler.SetTrustedProxyHops(cfg.HTTP.TrustedProxyHops)
	uiHandler.SetSecureCookie(cfg.Session.SecureOnly)
	uiHandler.SetBaseURL(cfg.BaseURL)
	uiHandler.SetSessionCookieName(cfg.Session.CookieName)
	uiHandler.SetSessionSecret(cfg.Session.Secret)
	uiHandler.SetTelegramGatewayClient(telegramgateway.New(telegramgateway.Config{
		Token: cfg.Telegram.GatewayToken,
		Log:   log,
	}))
	uiHandler.SetMailer(mailer.New(cfg.SMTP, log))

	// Every employee of a منشأة spends against that منشأة's own Gateway key.
	//
	// The four hand-rolled copies of this — two here, one in the dashboard
	// handler, one in the admin handler — each provisioned inline on the request
	// path and each minted a fresh key every time, which revoked the one before
	// it. tenantKeyProvisioner does the same job once, with a per-organisation
	// lock, a validated cache, and a plan that follows the subscription.
	keyResolverUI := func(ctx context.Context, orgID int64) (string, error) {
		return tenantKeys.Key(ctx, orgID), nil
	}

	// The saving-list import reaches the shared cache through the handler,
	// because that is where its staging runs.
	uiHandler.SetMatchMemory(sharedMatchMemory)
	uiHandler.SetCoverageService(workflow.NewCoverageService(db))

	// Tenant key resolution is wired unconditionally, outside the `ai != nil`
	// block below. Approving a منشأة provisions its Gateway identity through
	// this port, and that has to keep working on a deployment where the
	// completion client is absent — otherwise approval silently skips
	// provisioning and the tenant is left with no user and no key.
	uiHandler.SetTenantGatewayKeys(tenantKeys)

	compareRepoUI := comparePostgres.NewRepository(db)
	compareSvcUI := compare.NewService(compareRepoUI, log)
	compareMatcher := &compareMatcherAdapter{svc: newMatchingService(db)}
	compareSvcUI.SetMatcher(compareMatcher)
	compareSvcUI.SetMarketCatalogSearcher(compareMatcher)
	// The public خصومات السوق board's total and supplier list. Without this the
	// board still works and still uses its indexes — it just pays for the count
	// on every page view instead of once a minute. See market_board_service.go.
	if cacheHandle := deps.CacheHandle(); cacheHandle != nil {
		compareSvcUI.SetCache(cacheHandle)
	}
	if ai != nil {
		uiHandler.SetGatewayClient(ai)
		// The settings screen resets this when an operator changes the Gateway
		// credentials the admin panel's key was issued from.
		uiHandler.SetGatewayKeyCache(adminKeys)
		// The usage screens read the local ledger rather than calling the
		// Gateway on every render.
		uiHandler.SetAIUsage(aiusagePostgres.NewRepository(db))
		aiCapabilitiesSvc := aicapabilities.NewService(ai, log)
		aiCapabilitiesSvc.SetKeyResolver(keyResolverUI)
		compareSvcUI.SetMatchEnhancer(aiCapabilitiesSvc)

		// The catalogue import's three mapping calls: which column is which
		// field, and which existing category and pharmaceutical form each of the
		// file's distinct words means. Three requests per import regardless of
		// how many rows it has; the rows themselves never reach a model.
		mapper := cataloggw.NewMapper(ai, log)
		mapper.SetKeyResolver(cataloggw.KeyResolver(keyResolverUI))
		catSvcUI.SetAIMapper(mapper)
		// The fourth call, and the only one that is about rows: the products
		// similarity could not tie to an existing catalogue entry, adjudicated
		// in batches of twenty-five against a shortlist the importer retrieved.
		// Without it the import matched barcodes and identical spellings only,
		// and staged everything else as a new product.
		// The administrator's import asks the same question as the other three,
		// so it asks it through the same capability rather than through a third
		// prompt of its own. The mapper still answers the two questions that are
		// genuinely its own — which column is which, and what a category word
		// means — and those are asked once per file, not once per row.
		catSvcUI.SetMatchAdjudicator(aiCapabilitiesSvc)
		// The vendor import runs the smart order's enhancement stage: the same
		// system prompt, the same shared catalogue window, the same guards, and
		// the same decision cache in catalog.match_decisions — so an answer
		// bought by a pharmacy's order is free to the vendor whose price list
		// asks the same question, and there is one prompt to tune rather than
		// two that drift.
		//
		// Every importer is handed the capability service itself: it is both
		// the proposal pass (matchflow.Enhancer) and the pair check
		// (matchflow.Verifier), and an adapter that forwarded only the first
		// silently switched the second off.
		enhancer := aiCapabilitiesSvc
		ingSvcUI.SetEnhancer(enhancer)
		// The saving-list import runs the same stage through the same adapter.
		// It was the last of the four importers without one, and giving it a
		// second implementation would have been the mistake this whole refactor
		// exists to undo.
		uiHandler.SetMatchEnhancer(enhancer)
	}
	if storageClient != nil {
		compareSvcUI.SetStorage(storageClient)
	}
	uiHandler.SetCompareService(compareSvcUI)

	if storageClient != nil {
		uiHandler.SetStorage(storageClient)
	}
	// The public surface publishes supplier identity, net supply price, stock
	// and expiry to callers who have not signed in. The guard meters that; the
	// Redis handle is resolved per request because the listener opens before
	// Redis is dialled, and a client captured here would be nil forever.
	uiHandler.SetScrapeGuard(antiscrape.New(antiscrape.Options{
		Enabled: cfg.Scrape.Enabled,
		Redis: func() *redis.Client {
			if c := deps.CacheHandle(); c != nil {
				return c.Redis()
			}
			return nil
		},
		Log:              log,
		KeyPrefix:        "dawa24:" + string(cfg.Env) + ":antiscrape:",
		TrustedProxyHops: cfg.HTTP.TrustedProxyHops,
		PenaltyTTL:       cfg.Scrape.PenaltyTTL,
	}))
	uiHandler.SetGuestListingLimits(cfg.Scrape.GuestMaxPage, cfg.Scrape.GuestMaxPageSize)
	uiHandler.SetTurnstile(turnstile.New(cfg.Turnstile, log))
	uiHandler.SetVerificationRequirements(cfg.Auth.RequireEmailVerification, cfg.Auth.RequirePhoneVerification)

	uiHandler.SetAssistantRepository(assistantPostgres.NewRepository(db))
	uiHandler.SetPermissionResolver(permissions)
	// The /admin/system-pages screen. The enforcement engine itself is started
	// in newRouter; this is only the store the screen reads and writes.
	uiHandler.SetPageControlStore(pagecontrol.NewStore(db))
	pagecontrol.SetDisabledHandler(uiHandler.PageMaintenanceHandler)
	// A company that has no roles yet gets them the first time its owner opens
	// the roles or team screen. The boot seeder covers companies that already
	// existed; this covers one registered while the process was running, and a
	// registration whose seeding step failed.
	uiHandler.SetRoleSeeder(func(ctx context.Context, orgID int64, orgType string) error {
		return rbac.EnsureCompanyRoles(ctx, db, orgID, orgType)
	})

	// Smart ordering (specs/001-smart-ordering-system).
	smartOrderSvc, smartOrderAuto := wireSmartOrder(db, uiHandler, orgSvcUI, workflow.NewCoverageService(db), commSvcUI, uiAvailability, ai, uiProgress, log)
	if smartOrderSvc != nil && orgSvcUI != nil {
		// The ERP API drafts smart orders through the same service the website
		// uses, and the autopilot completes them (owner decision 2026-12-17).
		drafter := &erpSmartOrderDrafter{runs: smartOrderSvc, orgs: orgSvcUI, ai: ai, grants: permissions, log: log}
		if smartOrderAuto != nil {
			drafter.auto = smartOrderAuto
			drafter.status = smartOrderAuto
		}
		deps.erpSmartOrder.bind(drafter)
	}

	// Unified durable imports (Task 18).
	wireImports(db, uiHandler, catSvcUI, progressHub, uiProgress, log)

	// Audience-gated UI groups (Rebuild V2 §1.3). Every route is registered
	// under exactly one group; a route living outside these groups means it is
	// reachable by anyone regardless of account type — test/route_audience_test.go
	// walks the app the same way admin_guard_test.go does and forbids that.
	return uiHandler
}

// redisHandle resolves the cache client, which may not be dialled yet.
//
// The HTTP listener opens before Redis is connected, so a client captured at
// wiring time would be nil for the life of the process. Progress degrades to
// the JSON poll when it comes back nil, which is the same trade the rest of the
// platform makes with the cache.
func redisHandle(deps *dependencies) *redis.Client {
	if c := deps.CacheHandle(); c != nil {
		return c.Redis()
	}
	return nil
}

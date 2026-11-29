package supplierpayports

import (
	"fmt"
	billingpg "github.com/moqasem061-dot/dawa24/internal/modules/billing/postgres"
	"log/slog"

	"github.com/moqasem061-dot/dawa24/internal/modules/identity"
	"github.com/moqasem061-dot/dawa24/internal/modules/notifications"
	notificationspg "github.com/moqasem061-dot/dawa24/internal/modules/notifications/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/org"
	orgpg "github.com/moqasem061-dot/dawa24/internal/modules/org/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	supplierpaypg "github.com/moqasem061-dot/dawa24/internal/modules/supplierpay/postgres"
	"github.com/moqasem061-dot/dawa24/internal/platform/cache"
	"github.com/moqasem061-dot/dawa24/internal/platform/config"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/mailer"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
	"github.com/moqasem061-dot/dawa24/internal/platform/rbac"
	"github.com/moqasem061-dot/dawa24/internal/platform/secretbox"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryvegate"
)

// Deps are what both the server and the worker have when they build the
// connection service.
type Deps struct {
	Cache    *cache.Cache
	Config   *config.Config
	DB       *database.DB
	Log      *slog.Logger
	Identity *identity.Service
	Resolver *rbac.Resolver
}

// NewConnectionService builds the supplierpay connection service with the real
// repositories, the Stryve client and the adapters of this package. It fails
// when the encryption keys are missing or unusable: the process must not start
// serving a feature that cannot protect the credentials it stores.
func NewConnectionService(d Deps) (*supplierpay.ConnectionService, error) {
	box, err := secretbox.FromMaterial(d.Config.Secrets.Keys(), d.Config.Secrets.ActiveKeyID)
	if err != nil {
		return nil, fmt.Errorf("supplierpay: encryption keys: %w", err)
	}
	limiter := stryve.NewLimiter(stryve.LimiterConfig{GlobalRPM: d.Config.Stryve.GlobalRPM, Cache: d.Cache})
	client, err := stryve.New(stryve.Config{BaseURL: d.Config.Stryve.BaseURL, Limiter: limiter, Log: d.Log})
	if err != nil {
		return nil, fmt.Errorf("supplierpay: stryve client: %w", err)
	}
	orgSvc := org.NewService(orgpg.NewRepository(d.DB), d.Log)
	notifSvc := notifications.NewService(notificationspg.NewRepository(d.DB), d.Log)
	repo := supplierpaypg.NewRepository(d.DB).WithInvoiceChanged(InvoiceChanged(d.DB))
	invoices := supplierpay.NewInvoiceService(supplierpay.InvoiceDeps{Repo: repo, Queue: queue.NewLazyEnqueuer(d.DB, d.Log), Box: box})
	jobs := supplierpaypg.NewJobsRepository(d.DB).WithInvoiceChanged(InvoiceChanged(d.DB)).WithInvoiceResumer(invoices.OnConnectionPromoted)
	directory := Directory{Org: orgSvc, Resolver: d.Resolver, Identity: d.Identity, Log: d.Log}
	notifier := Notifier{Notifications: notifSvc, Mail: mailer.New(d.Config.SMTP, d.Log), Org: orgSvc, Log: d.Log}
	connections := supplierpay.NewConnectionService(supplierpay.ConnectionDeps{
		Repo:      repo,
		Callbacks: repo,
		Jobs:      jobs,
		Box:       box,
		Client:    client,
		StepUp:    StepUp{Identity: d.Identity},
		Notifier:  notifier,
		Dir:       directory,
		Log:       d.Log,
	})
	invoices.Work = jobs
	invoices.CancelRepo = jobs
	repo.WithConnectionCancellation(invoices.OnConnectionCancelled)
	invoices.Refunds = &supplierpay.RefundService{Invoices: invoices, Repo: jobs}
	invoices.Read = repo
	invoices.SupplierRead = repo
	invoices.Enabled = stryvegate.Enabled
	invoices.Availability = supplierpaypg.NewAdminRepository(d.DB)
	invoices.Admin = supplierpay.NewAdminService(supplierpay.AdminDeps{Repo: supplierpaypg.NewAdminRepository(d.DB), Invoices: invoices})
	orders := NewOrders(d.DB)
	invoices.Orders = orders
	invoices.AlternativeRepo = jobs
	invoices.Alternatives = Alternatives{Orders: orders, Billing: billingpg.NewRepository(d.DB)}
	jobs.WithOrderPaymentSync(invoices.LockPaymentOrder, invoices.SyncOrderPayment)
	invoices.Vault = connections.Vault()
	invoices.Signals = &supplierpay.SignalService{Repo: supplierpaypg.NewWebhookRepository(d.DB, invoices.Queue), Clock: invoices.Clock, Keys: invoices.Vault.SignalKeys, Invoices: invoices}
	invoices.Client = client
	invoices.Numbers = &supplierpay.BuyerNumberService{Repo: repo, Client: client, Vault: connections.Vault(), Clock: invoices.Clock, PayHosts: d.Config.Stryve.PayHosts}
	invoices.BaseURL = d.Config.BaseURL
	invoices.PayHosts = d.Config.Stryve.PayHosts
	invoices.Notifier, invoices.Dir, invoices.Log = notifier, directory, d.Log
	connections.Invoices = invoices
	return connections, nil
}

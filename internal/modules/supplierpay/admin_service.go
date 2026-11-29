package supplierpay

import (
	"context"
	"github.com/moqasem061-dot/dawa24/internal/platform/features"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryvegate"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
	"strings"
	"time"
	"unicode/utf8"
)

const PermAdmin = "platform.payment.stryve.manage"

type AdminInvoiceFilter struct {
	SupplierOrgID, After                         int64
	BuyerName, Status, OrderNumber, RefundStatus string
	From, To                                     *time.Time
	RefundOnly, FailuresOnly                     bool
}
type AdminConnection struct {
	OrganizationID                               int64
	SupplierName                                 i18n.Text
	Status                                       ConnectionStatus
	SuspendedAt, PendingEffectiveAt, LastErrorAt *time.Time
	SuspensionReason                             i18n.Text
	PendingVersion                               *int
	ClientIDHint, LastErrorCode                  string
}
type AdminInvoice struct {
	Invoice
	SupplierName, BuyerName     i18n.Text
	OrderNumber, ShipmentNumber string
	FailureAt                   *time.Time
}
type AdminChange struct {
	Action       string
	SupplierName i18n.Text
	At           time.Time
}
type AdminOverview struct {
	Enabled, Deployed           bool
	Connections                 []AdminConnection
	Invoices, Refunds, Failures []AdminInvoice
	Changes                     []AdminChange
	NextAfter                   int64
	Signals                     []AdminSignal
	AmountReviews               []AdminAmountReview
}
type AdminSuspension struct {
	SupplierOrgID, ActorUserID int64
	Reason                     i18n.Text
}
type AdminRepository interface {
	ClearAmountReview(context.Context, int64, int64, string) error
	AdminOverview(context.Context, AdminInvoiceFilter) (AdminOverview, error)
	Suspend(context.Context, AdminSuspension) error
	Unsuspend(context.Context, int64, int64) error
	AdminCheckTarget(context.Context, int64, int64) (*Invoice, error)
}
type AdminDeps struct {
	Repo     AdminRepository
	Invoices *InvoiceService
	SetFlag  func(context.Context, string, bool, int64) error
}
type AdminService struct{ AdminDeps }

func NewAdminService(d AdminDeps) *AdminService {
	if d.SetFlag == nil {
		d.SetFlag = features.Set
	}
	return &AdminService{AdminDeps: d}
}

func (s *AdminService) Overview(ctx context.Context, filter AdminInvoiceFilter) (AdminOverview, error) {
	validStatus := filter.Status == ""
	for _, status := range AllInvoiceStatuses() {
		if string(status) == filter.Status {
			validStatus = true
		}
	}
	if !validStatus || utf8.RuneCountInString(filter.BuyerName) > 100 || utf8.RuneCountInString(filter.OrderNumber) > 100 {
		return AdminOverview{}, apperr.Validation("supplierpay.admin.filter", "معايير البحث غير صالحة. Invalid search filters.", nil)
	}
	overview, err := s.Repo.AdminOverview(ctx, filter)
	overview.Deployed = stryvegate.DeploymentEnabled()
	overview.Enabled = features.Enabled(ctx, features.KeyStryveEnabled)
	return overview, err
}
func (s *AdminService) Switch(ctx context.Context, actorID int64, enabled bool) error {
	if actorID <= 0 {
		return apperr.NotFound("actor")
	}
	return s.SetFlag(ctx, features.KeyStryveEnabled, enabled, actorID)
}
func (s *AdminService) Suspend(ctx context.Context, in AdminSuspension) error {
	if in.SupplierOrgID <= 0 || in.ActorUserID <= 0 {
		return apperr.NotFound("connection")
	}
	reason := i18n.Text{"ar": strings.TrimSpace(in.Reason["ar"]), "en": strings.TrimSpace(in.Reason["en"])}
	if reason["ar"] == "" || reason["en"] == "" || utf8.RuneCountInString(reason["ar"]) > 500 || utf8.RuneCountInString(reason["en"]) > 500 {
		return apperr.Validation("supplierpay.suspension.reason", "اكتب سبباً بالعربية والإنجليزية، حتى 500 حرف لكل لغة. Enter a reason in Arabic and English, up to 500 characters each.", nil)
	}
	in.Reason = reason
	return s.Repo.Suspend(ctx, in)
}
func (s *AdminService) Unsuspend(ctx context.Context, supplierOrgID, actorID int64) error {
	if supplierOrgID <= 0 || actorID <= 0 {
		return apperr.NotFound("connection")
	}
	return s.Repo.Unsuspend(ctx, supplierOrgID, actorID)
}
func (s *AdminService) Check(ctx context.Context, invoiceID, actorID int64) error {
	if invoiceID <= 0 || actorID <= 0 {
		return apperr.NotFound("invoice")
	}
	invoice, err := s.Repo.AdminCheckTarget(ctx, invoiceID, actorID)
	if err != nil {
		return err
	}
	if invoice == nil {
		return apperr.NotFound("invoice")
	}
	return s.Invoices.Check(ctx, CheckRequest{InvoiceID: invoice.ID, SupplierOrgID: invoice.SupplierOrgID, ActorUserID: actorID, Source: SourceAdmin})
}

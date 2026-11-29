package supplierpay

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

type PrepareInvoice struct {
	Shipment          ShipmentInfo
	SupplierReference string
	ReturnTokenHash   []byte
}

type PreparedInvoice struct {
	ID     int64
	Status InvoiceStatus
}

type InvoiceRepository interface {
	PrepareInvoice(context.Context, pgx.Tx, PrepareInvoice) (PreparedInvoice, error)
	ResumeInvoices(context.Context, pgx.Tx, Promotion) ([]PreparedInvoice, error)
	SetReturnTokenHash(context.Context, pgx.Tx, queue.SupplierPayCreateInvoiceArgs, []byte) error
}

type InvoiceEnqueuer interface {
	EnqueueTx(context.Context, pgx.Tx, river.JobArgs, *river.InsertOpts) (*rivertype.JobInsertResult, error)
}

type InvoiceDeps struct {
	Repo            InvoiceRepository
	Queue           InvoiceEnqueuer
	Enabled         func(context.Context) bool
	Box             Secretbox
	Work            InvoiceWorkRepository
	Vault           *Vault
	Client          stryve.Client
	PayHosts        []string
	BaseURL         string
	Clock           Clock
	Notifier        Notifier
	Dir             Directory
	Log             *slog.Logger
	Orders          OrderPayments
	Availability    ConnectionAvailability
	Read            InvoiceReadRepository
	SupplierRead    SupplierInvoiceReader
	AlternativeRepo AlternativeRepository
	Alternatives    AlternativePayments
	Numbers         BuyerNumbers
	CancelRepo      CancellationRepository
	Refunds         *RefundService
	Admin           *AdminService
	Signals         *SignalService
}

type InvoiceService struct{ InvoiceDeps }

func NewInvoiceService(d InvoiceDeps) *InvoiceService {
	if d.Clock == nil {
		d.Clock = SystemClock{}
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &InvoiceService{InvoiceDeps: d}
}

// OnShipmentAccepted writes only local state in the caller's acceptance transaction.
// The unique invoice index chooses the winner of duplicate acceptance hooks.
func (s *InvoiceService) OnShipmentAccepted(ctx context.Context, tx pgx.Tx, shipment ShipmentInfo) error {
	if shipment.PaymentMethod != ProviderStryve || !s.Enabled(ctx) {
		return nil
	}
	if shipment.TotalAmount.Minor() <= 0 || shipment.ShipmentID <= 0 || shipment.SupplierOrgID <= 0 || shipment.BuyerOrgID <= 0 || shipment.BuyerBranchID <= 0 {
		return errors.New("supplierpay: invalid accepted shipment")
	}
	args, err := s.prepareAcceptedInvoice(ctx, tx, shipment)
	if err != nil || args.InvoiceID == 0 {
		return err
	}
	_, err = s.Queue.EnqueueTx(ctx, tx, args, nil)
	return err
}

func (s *InvoiceService) prepareAcceptedInvoice(ctx context.Context, tx pgx.Tx, shipment ShipmentInfo) (queue.SupplierPayCreateInvoiceArgs, error) {
	reference, err := NewSupplierReference(shipment.ShipmentNumber)
	if err != nil {
		return queue.SupplierPayCreateInvoiceArgs{}, err
	}
	token, hash, err := NewReturnToken()
	if err != nil {
		return queue.SupplierPayCreateInvoiceArgs{}, err
	}
	prepared, err := s.Repo.PrepareInvoice(ctx, tx, PrepareInvoice{Shipment: shipment, SupplierReference: reference, ReturnTokenHash: hash})
	if err != nil || prepared.ID == 0 || prepared.Status != StatusPreparing {
		return queue.SupplierPayCreateInvoiceArgs{}, err
	}
	return s.sealCreateJob(queue.SupplierPayCreateInvoiceArgs{InvoiceID: prepared.ID, SupplierOrgID: shipment.SupplierOrgID}, token)
}

func ReturnTokenAAD(orgID, invoiceID int64) []byte {
	return fmt.Appendf(nil, "supplierpay.invoice:%d:%d:return_token", orgID, invoiceID)
}

func (s *InvoiceService) sealCreateJob(args queue.SupplierPayCreateInvoiceArgs, token string) (queue.SupplierPayCreateInvoiceArgs, error) {
	keyID, sealed, err := s.Box.Encrypt([]byte(token), ReturnTokenAAD(args.SupplierOrgID, args.InvoiceID))
	args.ReturnTokenKeyID, args.ReturnTokenEnc = keyID, sealed
	return args, err
}

// OnConnectionPromoted resumes previously accepted shipments inside promotion's
// transaction, so no invoice can use the new destination before the hold ends.
func (s *InvoiceService) OnConnectionPromoted(ctx context.Context, tx pgx.Tx, p Promotion) error {
	invoices, err := s.Repo.ResumeInvoices(ctx, tx, p)
	if err != nil {
		return err
	}
	for _, invoice := range invoices {
		token, hash, err := NewReturnToken()
		if err != nil {
			return err
		}
		args, err := s.sealCreateJob(queue.SupplierPayCreateInvoiceArgs{InvoiceID: invoice.ID, SupplierOrgID: p.OrganizationID}, token)
		if err != nil {
			return err
		}
		if err := s.Repo.SetReturnTokenHash(ctx, tx, args, hash); err != nil {
			return err
		}
		if _, err := s.Queue.EnqueueTx(ctx, tx, args, nil); err != nil {
			return err
		}
	}
	return nil
}

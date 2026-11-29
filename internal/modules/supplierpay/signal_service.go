package supplierpay

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/secretbox"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
)

type SignalVersion struct {
	Version    int
	ValidUntil *time.Time
}
type SignalConnection struct {
	ID, OrganizationID int64
	Versions           []SignalVersion
}
type SignalRecord struct {
	Connection           SignalConnection
	Invoice              *InvoiceWork
	Kind, Outcome        string
	SignatureOK, Enqueue bool
	IPHash               []byte
}
type SignalRepository interface {
	ResolveCallback(context.Context, []byte) (*SignalConnection, error)
	ReturnConnection(context.Context, int64, int64) (*SignalConnection, error)
	FindSignalInvoice(context.Context, SignalConnection, string, string) (*InvoiceWork, error)
	RecordSignal(context.Context, SignalRecord) (bool, error)
}

type SignalService struct {
	Repo     SignalRepository
	Clock    Clock
	Keys     func(context.Context, SignalConnection) ([]stryve.SignalKey, error)
	Invoices *InvoiceService
}

// Receive stores only a bounded outcome. Signed paid=1 is never payment evidence;
// every accepted trigger queues the normal status check with its shared cooldown.
func (s *SignalService) Receive(ctx context.Context, target SignalConnection, owned *InvoiceWork, kind string, values url.Values, ipHash []byte) (bool, error) {
	if kind != "callback" && kind != "return" {
		return false, errors.New("supplierpay: invalid signal kind")
	}
	ctx = database.WithTenant(ctx, target.OrganizationID)
	keys, err := s.Keys(ctx, target)
	if err != nil {
		return false, err
	}
	signatureErr := stryve.VerifySignal(keys, values, s.Clock.Now())
	record := SignalRecord{Connection: target, Kind: kind, IPHash: ipHash, SignatureOK: signatureErr == nil, Invoice: owned}
	if signatureErr != nil {
		record.Outcome = "bad_signature"
		if errors.Is(signatureErr, stryve.ErrWeakSignalFields) {
			record.Outcome = "weak_fields"
		}
		record.Enqueue = kind == "return" && owned != nil
	} else {
		remote, validID := signedInvoiceID(values)
		reference := values.Get("supplier_reference")
		if owned == nil && validID {
			record.Invoice, err = s.Repo.FindSignalInvoice(ctx, target, reference, remote)
			if err != nil {
				return false, err
			}
		}
		if !validID || record.Invoice == nil || owned != nil && (owned.SupplierReference != reference || owned.StryveInvoiceID != remote) {
			record.Outcome = "unknown_reference"
			// An owned return still gets its ordinary check without trusting foreign values.
			record.Enqueue = kind == "return" && owned != nil
		} else {
			record.Outcome = "checked"
			record.Enqueue = true
			minor, amountErr := strconv.ParseInt(values.Get("amount"), 10, 64)
			if amountErr != nil || minor != record.Invoice.Amount.Minor() {
				record.Outcome = "amount_mismatch"
			}
		}
	}
	flagged, err := s.Repo.RecordSignal(ctx, record)
	if err != nil {
		return false, err
	}
	if flagged && s.Invoices != nil && record.Invoice != nil {
		work := record.Invoice
		s.Invoices.notifyInvoiceGroup(ctx, 0, "platform.payment.stryve.manage", Event("supplierpay.amount_mismatch"), map[string]string{"order_number": work.OrderNumber, "shipment_number": work.ShipmentNumber, "amount": work.Amount.String()})
	}
	return signatureErr == nil || kind == "return", nil
}

func signedInvoiceID(values url.Values) (string, bool) {
	fields := "," + values.Get("signed_field_names") + ","
	id := ""
	for _, name := range []string{"stryve_reference", "stryve_invoice_id"} {
		if !strings.Contains(fields, ","+name+",") {
			continue
		}
		candidate := values.Get(name)
		if candidate == "" || len(candidate) > 256 || id != "" && id != candidate {
			return "", false
		}
		id = candidate
	}
	return id, id != ""
}

func (v *Vault) SignalKeys(ctx context.Context, target SignalConnection) ([]stryve.SignalKey, error) {
	keys := make([]stryve.SignalKey, 0, len(target.Versions))
	for _, version := range target.Versions {
		sealed, err := v.repo.LoadCredentials(ctx, target.OrganizationID, version.Version)
		if err != nil {
			return nil, err
		}
		plain, err := v.box.Decrypt(sealed.KeyID, sealed.SigningKeyEnc, CredentialAAD(target.OrganizationID, ColSigningKey, version.Version))
		if err != nil {
			return nil, err
		}
		keys = append(keys, stryve.SignalKey{Secret: string(plain), ValidUntil: version.ValidUntil})
		secretbox.Zero(plain)
	}
	return keys, nil
}

package supplierpay

import (
	"context"
	"errors"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
)

// Check takes a trusted target resolved by a worker or an ownership-checked UI
// read. ClaimCheck shares one database cooldown across every source and process.
func (s *InvoiceService) Check(ctx context.Context, request CheckRequest) error {
	switch request.Source {
	case SourceJob, SourceBuyer, SourceSupplier, SourceAdmin, SourceReturn:
	default:
		return errors.New("supplierpay: invalid check source")
	}
	work, err := s.Work.ClaimCheck(ctx, request, s.Clock.Now())
	if err != nil || work == nil {
		return err
	}
	ctx = database.WithTenant(ctx, work.SupplierOrgID)
	cred, err := s.Vault.Open(ctx, work.ConnectionID, work.SupplierOrgID, *work.CredentialsVer)
	var res stryve.StatusResult
	if err == nil {
		priority := stryve.Background
		if request.Source == SourceBuyer || request.Source == SourceReturn {
			priority = stryve.BuyerInitiated
		}
		res, err = s.Client.CheckStatus(stryve.WithPriority(ctx, priority), cred, stryve.InvoiceRef{InvoiceID: work.StryveInvoiceID})
		if err == nil && res.InvoiceID != work.StryveInvoiceID {
			err = &stryve.Error{Code: stryve.CodeUnexpected}
		}
	}
	return s.saveCheck(ctx, request, *work, res, err)
}

// Codes recorded on an invoice when Stryve answered but it is not paid in a way
// people should see. They keep the normal schedule (no one-minute retry).
const (
	CodeAmountMismatch = "amount_mismatch"
	CodeUnknownStatus  = "unknown_status"
	CodeRemotePrefix   = "remote_" // + rejected, cancelled, partially_paid
)

// statusCode maps a successful check-status answer to (paid, code). Only
// "paid" with a matching amount is paid (supplier-integration docs: pending,
// overdue, processing and waiting_settlement are simply not paid yet).
func statusCode(work InvoiceWork, res stryve.StatusResult) (bool, string) {
	switch {
	case !res.Status.Known():
		return false, CodeUnknownStatus
	case res.HasAmount && res.Amount.Minor() != work.Amount.Minor():
		return false, CodeAmountMismatch
	case res.Status == stryve.StatusPaid:
		return true, ""
	case res.Status == stryve.StatusRejected, res.Status == stryve.StatusCancelled, res.Status == stryve.StatusPartiallyPaid:
		return false, CodeRemotePrefix + string(res.Status)
	}
	return false, ""
}

func (s *InvoiceService) saveCheck(ctx context.Context, request CheckRequest, work InvoiceWork, res stryve.StatusResult, cause error) error {
	now := s.Clock.Now()
	answer := CheckAnswer{Request: request, Invoice: work.Invoice, At: now}
	if cause == nil {
		answer.Paid, answer.Code = statusCode(work, res)
	}
	if next, scheduled := NextCheckAt(work.CreatedAt, now); scheduled {
		answer.NextCheckAt = &next
	}
	if cause != nil {
		answer.Code = string(stryve.CodeOf(cause))
		if answer.Code == "" {
			answer.Code = string(stryve.CodeUnavailable)
		}
		next := now.Add(time.Minute)
		answer.NextCheckAt = &next
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	changed, err := s.Work.ApplyCheck(persist, answer)
	if err != nil {
		return err
	}
	if changed {
		s.notifyInvoice(persist, work, EventPaid, "")
	}
	if cause == nil && answer.Code == CodeAmountMismatch && work.LastErrorCode != CodeAmountMismatch {
		// Alert once per mismatch, not on every scheduled check.
		s.notifyInvoiceGroup(persist, 0, "platform.payment.stryve.manage", Event("supplierpay.amount_mismatch"),
			map[string]string{"order_number": work.OrderNumber, "shipment_number": work.ShipmentNumber, "amount": work.Amount.String()})
	}
	return cause
}

func (s *InvoiceService) RecheckDue(ctx context.Context) error {
	requests, err := s.Work.DueChecks(ctx, s.Clock.Now())
	if err != nil {
		return err
	}
	var firstErr error
	for _, request := range requests {
		request.Source = SourceJob
		if err := s.Check(ctx, request); err != nil {
			s.Log.WarnContext(ctx, "supplierpay: scheduled check failed", "invoice_id", request.InvoiceID, "error", err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

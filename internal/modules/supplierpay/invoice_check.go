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
		if err == nil && (res.InvoiceID != work.StryveInvoiceID || (res.Status != stryve.StatusPaid && res.Status != stryve.StatusPending)) {
			err = &stryve.Error{Code: stryve.CodeUnexpected}
		}
	}
	return s.saveCheck(ctx, request, *work, res, err)
}

func (s *InvoiceService) saveCheck(ctx context.Context, request CheckRequest, work InvoiceWork, res stryve.StatusResult, cause error) error {
	now := s.Clock.Now()
	answer := CheckAnswer{Request: request, Invoice: work.Invoice, Paid: cause == nil && res.Status == stryve.StatusPaid, At: now}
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

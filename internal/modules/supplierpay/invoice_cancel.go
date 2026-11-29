package supplierpay

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"time"
)

type ShipmentCancellation struct {
	ShipmentID, SupplierOrgID, OrderID, ActorUserID int64
	Reason, Source                                  string
}
type CancelRequest struct {
	InvoiceID, SupplierOrgID, ActorUserID int64
	Reason, Source                        string
}
type CancellationAnswer struct {
	Work     InvoiceWork
	Request  CancelRequest
	RemoteID string
	Paid     bool
	At       time.Time
}
type CancellationResult struct {
	Work          InvoiceWork
	Changed, Paid bool
}
type CancellationFailure struct {
	Work            InvoiceWork
	Code            string
	At, NextAttempt time.Time
}
type CancellationRepository interface {
	RequestCancellation(context.Context, pgx.Tx, ShipmentCancellation) ([]CancelRequest, error)
	ConnectionCancellations(context.Context, pgx.Tx, int64, int64) ([]CancelRequest, error)
	ClaimCancellation(context.Context, CancelRequest, time.Time) (*InvoiceWork, error)
	ApplyCancellation(context.Context, CancellationAnswer) (CancellationResult, error)
	CancellationFailed(context.Context, CancellationFailure) error
}

func (s *InvoiceService) OnShipmentCancelled(ctx context.Context, tx pgx.Tx, in ShipmentCancellation) error {
	requests, err := s.CancelRepo.RequestCancellation(ctx, tx, in)
	if err != nil {
		return err
	}
	return s.enqueueCancellations(ctx, tx, requests)
}

func (s *InvoiceService) OnConnectionCancelled(ctx context.Context, tx pgx.Tx, connectionID, actorID int64) (int, error) {
	requests, err := s.CancelRepo.ConnectionCancellations(ctx, tx, connectionID, actorID)
	if err != nil {
		return 0, err
	}
	return len(requests), s.enqueueCancellations(ctx, tx, requests)
}

func (s *InvoiceService) enqueueCancellations(ctx context.Context, tx pgx.Tx, requests []CancelRequest) error {
	for _, request := range requests {
		_, err := s.Queue.EnqueueTx(ctx, tx, queue.SupplierPayCancelInvoiceArgs{InvoiceID: request.InvoiceID, SupplierOrgID: request.SupplierOrgID, ActorUserID: request.ActorUserID, Reason: request.Reason, Source: request.Source}, nil)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *InvoiceService) CancelInvoice(ctx context.Context, request CancelRequest) error {
	work, err := s.CancelRepo.ClaimCancellation(ctx, request, s.Clock.Now())
	if err != nil || work == nil {
		return err
	}
	remoteID, paid, err := s.cancelRemote(ctx, *work)
	if err != nil {
		return s.recordCancellationFailure(ctx, *work, err)
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	result, err := s.CancelRepo.ApplyCancellation(persist, CancellationAnswer{Work: *work, Request: request, RemoteID: remoteID, Paid: paid, At: s.Clock.Now()})
	if err != nil {
		return err
	}
	if result.Changed {
		if result.Paid {
			s.notifyInvoice(persist, result.Work, EventPaid, "")
		}
		event := EventInvoiceCancelled
		if result.Work.Status == StatusRefundDue {
			event = EventRefundDue
		}
		s.notifyInvoice(persist, result.Work, event, "")
	}
	return nil
}

func (s *InvoiceService) cancelRemote(ctx context.Context, work InvoiceWork) (string, bool, error) {
	if work.Status == StatusPaid {
		return work.StryveInvoiceID, true, nil
	}
	if work.StryveInvoiceID == "" && work.CreateAttempts == 0 {
		return "", false, nil
	}
	if work.CredentialsVer == nil {
		return "", false, ErrInvoiceUnavailable
	}
	cred, err := s.Vault.Open(ctx, work.ConnectionID, work.SupplierOrgID, *work.CredentialsVer)
	if err != nil {
		return "", false, err
	}
	remoteID := work.StryveInvoiceID
	if remoteID == "" {
		answer, err := s.Client.CheckStatus(ctx, cred, stryve.InvoiceRef{SupplierReference: work.SupplierReference})
		if stryve.CodeOf(err) == stryve.CodeNotFound {
			// A create attempt may still finish upstream. Keep the local invoice
			// blocked and retry rather than leave a late remote invoice orphaned.
			return "", false, ErrInvoiceUnavailable
		}
		if err != nil {
			return "", false, err
		}
		adopted, err := adoptInvoice(work.Invoice, answer, s.PayHosts)
		if err != nil {
			return "", false, err
		}
		remoteID = adopted.InvoiceID
		if answer.Status == stryve.StatusPaid {
			return remoteID, true, nil
		}
	}
	_, cancelErr := s.Client.CancelInvoice(ctx, cred, stryve.InvoiceRef{InvoiceID: remoteID})
	answer, checkErr := s.Client.CheckStatus(ctx, cred, stryve.InvoiceRef{InvoiceID: remoteID})
	if checkErr == nil && answer.InvoiceID == remoteID && answer.Status == stryve.StatusPaid {
		return remoteID, true, nil
	}
	if cancelErr == nil && (stryve.CodeOf(checkErr) == stryve.CodeNotFound || checkErr == nil && answer.InvoiceID == remoteID && answer.Status == "cancelled") {
		return remoteID, false, nil
	}
	if cancelErr != nil {
		return "", false, cancelErr
	}
	if checkErr != nil {
		return "", false, checkErr
	}
	return "", false, &stryve.Error{Code: stryve.CodeUnexpected}
}

func (s *InvoiceService) recordCancellationFailure(ctx context.Context, work InvoiceWork, cause error) error {
	delay := CreateBackoff(work.CancelAttempts)
	code := string(stryve.CodeOf(cause))
	if code == "" {
		code = string(stryve.CodeUnexpected)
	}
	var remote *stryve.Error
	if errors.As(cause, &remote) && remote.RetryAfter > delay {
		delay = remote.RetryAfter
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	now := s.Clock.Now()
	if err := s.CancelRepo.CancellationFailed(persist, CancellationFailure{Work: work, Code: code, At: now, NextAttempt: now.Add(delay)}); err != nil {
		return err
	}
	if work.CancelAttempts == 5 {
		s.notifyInvoice(persist, work, EventConnectionFailing, "cancel_failed")
	}
	return &InvoiceRetry{After: delay, Cause: cause}
}

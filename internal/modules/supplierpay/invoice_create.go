package supplierpay

import (
	"context"
	"crypto/subtle"
	"errors"
	"strings"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
	"github.com/moqasem061-dot/dawa24/internal/platform/secretbox"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
)

func (s *InvoiceService) CreateInvoice(ctx context.Context, args queue.SupplierPayCreateInvoiceArgs) error {
	work, err := s.Work.ClaimCreate(ctx, args, s.Clock.Now())
	if err != nil || work == nil {
		return err
	}
	remote, err := s.createRemote(ctx, args, *work)
	if err != nil {
		return s.recordCreateFailure(ctx, *work, err)
	}
	changed, err := s.Work.InvoiceCreated(ctx, CreatedInvoice{Invoice: work.Invoice, Remote: remote, At: s.Clock.Now()})
	if err != nil {
		return err
	}
	if changed {
		s.notifyInvoice(ctx, *work, EventPaymentOpened, "")
	}
	return nil
}

func (s *InvoiceService) createRemote(ctx context.Context, args queue.SupplierPayCreateInvoiceArgs, work InvoiceWork) (stryve.CreateInvoiceResult, error) {
	returnURL, err := s.createReturnURL(args, work.ReturnTokenHash)
	if err != nil {
		return stryve.CreateInvoiceResult{}, err
	}
	cred, err := s.Vault.Open(ctx, work.ConnectionID, work.SupplierOrgID, *work.CredentialsVer)
	if err != nil {
		return stryve.CreateInvoiceResult{}, err
	}
	if work.CreateAttempts > 1 {
		res, err := s.Client.CheckStatus(ctx, cred, stryve.InvoiceRef{SupplierReference: work.SupplierReference})
		if err == nil {
			return adoptInvoice(work.Invoice, res, s.PayHosts)
		}
		if stryve.CodeOf(err) != stryve.CodeNotFound {
			return stryve.CreateInvoiceResult{}, err
		}
	}
	remote, err := s.Client.CreateInvoice(ctx, cred, stryve.CreateInvoiceRequest{
		SupplierReference: work.SupplierReference, Amount: work.Amount, Description: work.ShipmentNumber, ReturnURL: returnURL})
	if err != nil {
		return stryve.CreateInvoiceResult{}, err
	}
	remote.RedirectURL, err = ValidatePayURL(remote.RedirectURL, s.PayHosts)
	return remote, err
}

func (s *InvoiceService) createReturnURL(args queue.SupplierPayCreateInvoiceArgs, hash []byte) (string, error) {
	token, err := s.Box.Decrypt(args.ReturnTokenKeyID, args.ReturnTokenEnc, ReturnTokenAAD(args.SupplierOrgID, args.InvoiceID))
	if err != nil {
		return "", err
	}
	defer secretbox.Zero(token)
	if subtle.ConstantTimeCompare(HashReturnToken(string(token)), hash) != 1 {
		return "", errors.New("supplierpay: create job token mismatch")
	}
	return strings.TrimRight(s.BaseURL, "/") + "/payments/stryve/return/" + string(token), nil
}

func (s *InvoiceService) recordCreateFailure(ctx context.Context, work InvoiceWork, cause error) error {
	now := s.Clock.Now()
	delay := CreateBackoff(work.CreateAttempts)
	code := string(stryve.CodeOf(cause))
	if code == "" {
		code = string(stryve.CodeUnexpected)
	}
	var remoteError *stryve.Error
	timedOut := errors.Is(cause, context.DeadlineExceeded) || (errors.As(cause, &remoteError) && remoteError.TimedOut)
	if remoteError != nil && remoteError.RetryAfter > delay {
		delay = remoteError.RetryAfter
	}
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.Work.CreateFailed(persistCtx, CreateFailure{Invoice: work.Invoice, Code: code, TimedOut: timedOut, At: now, NextAttempt: now.Add(delay)}); err != nil {
		return err
	}
	if work.CreateAttempts == 5 || code == string(stryve.CodeSignatureRejected) || errors.Is(cause, ErrUnsafeAdoption) || errors.Is(cause, ErrUnsafePayURL) {
		s.notifyInvoice(persistCtx, work, EventConnectionFailing, code)
	}
	return &InvoiceRetry{After: delay, Cause: cause}
}

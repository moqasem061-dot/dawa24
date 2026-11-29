package supplierpay

import (
	"context"
	"errors"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
)

type NumberTarget struct{ BuyerOrgID, BuyerBranchID, OrderID, ActorUserID int64 }
type NumberCandidate struct {
	Mobile, Source string
	Confirmed      bool
}

func (NumberCandidate) String() string { return "supplierpay.NumberCandidate{[redacted]}" }

type NumberLookup struct {
	Target       NumberTarget
	Suffix, Kind string
	At           time.Time
}
type NumberAnswer struct {
	Found     bool
	SignupURL string
}

type BuyerNumbers interface {
	Resolve(context.Context, Invoice, int64) (NumberAnswer, error)
	Confirm(context.Context, Invoice, int64, string) (NumberAnswer, error)
	Confirmed(context.Context, Invoice) (bool, error)
	Change(context.Context, NumberTarget, string) error
}

func (s *BuyerNumberService) Confirmed(ctx context.Context, invoice Invoice) (bool, error) {
	return s.Repo.NumberConfirmed(ctx, NumberTargetFor(invoice, 0))
}

type BuyerNumberRepository interface {
	NumberCandidates(context.Context, NumberTarget) ([]NumberCandidate, error)
	ReserveNumberLookup(context.Context, NumberLookup) error
	SaveBuyerNumber(context.Context, NumberTarget, NumberCandidate, time.Time) error
	NumberConfirmed(context.Context, NumberTarget) (bool, error)
}

type BuyerNumberService struct {
	Repo     BuyerNumberRepository
	Client   stryve.Client
	Vault    *Vault
	Clock    Clock
	PayHosts []string
}

func NumberTargetFor(invoice Invoice, actorID int64) NumberTarget {
	return NumberTarget{BuyerOrgID: invoice.BuyerOrgID, BuyerBranchID: invoice.BuyerBranchID, OrderID: invoice.OrderID, ActorUserID: actorID}
}

func (s *BuyerNumberService) Resolve(ctx context.Context, invoice Invoice, actorID int64) (NumberAnswer, error) {
	cred, err := s.numberCredentials(ctx, invoice)
	if err != nil {
		return NumberAnswer{}, err
	}
	return s.resolveWithCredentials(ctx, NumberTargetFor(invoice, actorID), cred)
}

func (s *BuyerNumberService) resolveWithCredentials(ctx context.Context, target NumberTarget, cred stryve.Credentials) (NumberAnswer, error) {
	candidates, err := s.Repo.NumberCandidates(ctx, target)
	if err != nil {
		return NumberAnswer{}, err
	}
	seen := map[string]bool{}
	for _, candidate := range candidates {
		mobile, valid := NormalizeMobile(candidate.Mobile)
		if !valid || seen[mobile] {
			continue
		}
		seen[mobile] = true
		candidate.Mobile = mobile
		if candidate.Confirmed {
			// Already confirmed with Stryve for this branch: no new lookup, so
			// repeated Pay presses do not spend the buyer's lookup budget.
			return NumberAnswer{Found: true}, nil
		}
		found, err := s.lookup(ctx, target, cred, candidate, "auto")
		if IsNumberRateLimited(err) {
			// Automatic lookups are a convenience: when their budget is spent,
			// ask the buyer to type the number instead of failing the payment.
			return NumberAnswer{}, nil
		}
		if err != nil {
			return NumberAnswer{}, err
		}
		if found {
			return NumberAnswer{Found: true}, nil
		}
	}
	return NumberAnswer{}, nil
}

func (s *BuyerNumberService) Confirm(ctx context.Context, invoice Invoice, actorID int64, raw string) (NumberAnswer, error) {
	mobile, valid := NormalizeMobile(raw)
	if !valid {
		return NumberAnswer{}, invalidMobile()
	}
	cred, err := s.numberCredentials(ctx, invoice)
	if err != nil {
		return NumberAnswer{}, err
	}
	candidate := NumberCandidate{Mobile: mobile, Source: "typed"}
	found, err := s.lookup(ctx, NumberTargetFor(invoice, actorID), cred, candidate, "typed")
	if err != nil {
		return NumberAnswer{}, err
	}
	if found {
		return NumberAnswer{Found: true}, nil
	}
	// The typed form is an explicit request to find or sign up this number.
	link, err := s.Client.SignupLink(stryve.WithPriority(ctx, stryve.BuyerInitiated), cred, mobile)
	if errors.Is(err, stryve.ErrAlreadyRegistered) {
		// Registered, but check-number said it cannot use money features yet.
		return NumberAnswer{}, notReadyMobile()
	}
	if err != nil {
		return NumberAnswer{}, err
	}
	link, err = ValidatePayURL(link, s.PayHosts)
	return NumberAnswer{SignupURL: link}, err
}

func (s *BuyerNumberService) lookup(ctx context.Context, target NumberTarget, cred stryve.Credentials, candidate NumberCandidate, kind string) (bool, error) {
	if err := s.Repo.ReserveNumberLookup(ctx, NumberLookup{Target: target, Suffix: MobileSuffix(candidate.Mobile), Kind: kind, At: s.Clock.Now()}); err != nil {
		return false, err
	}
	found, err := s.Client.CheckNumber(stryve.WithPriority(ctx, stryve.BuyerInitiated), cred, candidate.Mobile)
	if err != nil {
		return false, err
	}
	candidate.Confirmed = found
	if found || kind == "typed" {
		if err := s.Repo.SaveBuyerNumber(ctx, target, candidate, s.Clock.Now()); err != nil {
			return false, err
		}
	}
	return found, nil
}

func (s *BuyerNumberService) Change(ctx context.Context, target NumberTarget, raw string) error {
	mobile, valid := NormalizeMobile(raw)
	if !valid {
		return invalidMobile()
	}
	return s.Repo.SaveBuyerNumber(ctx, target, NumberCandidate{Mobile: mobile, Source: "typed"}, s.Clock.Now())
}

func (s *BuyerNumberService) numberCredentials(ctx context.Context, invoice Invoice) (stryve.Credentials, error) {
	if invoice.Status != StatusAwaitingPayment || invoice.CancelRequestedAt != nil || invoice.CredentialsVer == nil {
		return stryve.Credentials{}, ErrInvoiceUnavailable
	}
	return s.Vault.Open(database.WithTenant(ctx, invoice.SupplierOrgID), invoice.ConnectionID, invoice.SupplierOrgID, *invoice.CredentialsVer)
}

// NumberRateLimitCode identifies the buyer-number lookup budget error.
const NumberRateLimitCode = "supplierpay.number.rate_limited"

// IsNumberRateLimited reports whether err is the lookup budget error.
func IsNumberRateLimited(err error) bool {
	e, ok := apperr.As(err)
	return ok && e.Code == NumberRateLimitCode
}

func notReadyMobile() error {
	return apperr.Validation("supplierpay.number.not_ready", "هذا الرقم له حساب في سترايف لكنه غير مفعّل للدفع بعد. فعّل المحفظة من تطبيق سترايف ثم حاول مرة أخرى. This number has a Stryve account that is not ready for payments yet. Activate your wallet in the Stryve app, then try again.", nil)
}

func invalidMobile() error {
	return apperr.Validation("supplierpay.number.invalid", "أدخل رقم موبايل مصرياً صحيحاً. Enter a valid Egyptian mobile number.", nil)
}

package promo

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
)

// creditLedgerRepo records every credit movement so the whole request lifecycle
// can be asserted as a balance, which is what a vendor actually experiences.
type creditLedgerRepo struct {
	Repository
	purchase   *SponsorshipPurchase
	pkg        *OfferPackage
	requests   map[int64]*SponsorshipRequest
	nextID     int64
	movements  []int
	reasons    []CreditReason
	cancelled  map[int64]bool
	activated  map[int64]bool
	refundFail bool
}

func newCreditLedgerRepo() *creditLedgerRepo {
	return &creditLedgerRepo{
		purchase: &SponsorshipPurchase{
			ID: 1, PackageID: 10, OrganizationID: 5,
			CreditsTotal: 3, CreditsUsed: 0, Status: "active",
			ExpiresAt: time.Now().Add(30 * 24 * time.Hour),
		},
		pkg:       &OfferPackage{ID: 10, DurationDays: 30},
		requests:  map[int64]*SponsorshipRequest{},
		nextID:    100,
		cancelled: map[int64]bool{},
		activated: map[int64]bool{},
	}
}

func (m *creditLedgerRepo) GetPackageByID(_ context.Context, _ int64) (*OfferPackage, error) {
	return m.pkg, nil
}
func (m *creditLedgerRepo) ListActiveSponsorshipPurchasesByOrg(_ context.Context, _ int64) ([]*SponsorshipPurchase, error) {
	return []*SponsorshipPurchase{m.purchase}, nil
}

// The ledger mock records the same signed movement the old counter API took,
// so the assertions below still read as "one charge, one refund" — but it now
// also proves each movement arrives with a reason attached.
func (m *creditLedgerRepo) ConsumeSponsorshipCredits(
	_ context.Context, in ConsumeCredits,
) (*CreditEntry, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	if in.Refund && m.refundFail {
		return nil, apperr.New(apperr.KindUnavailable, "promo.credit_refund_failed", "refund unavailable")
	}
	used := in.Credits
	if in.Refund {
		used = -in.Credits
	}
	m.movements = append(m.movements, used)
	m.reasons = append(m.reasons, in.Reason)
	m.purchase.CreditsUsed += used
	return &CreditEntry{
		PurchaseID:   in.PurchaseID,
		Delta:        in.Delta(),
		BalanceAfter: m.purchase.CreditsTotal - m.purchase.CreditsUsed,
		Reason:       in.Reason,
	}, nil
}

func (m *creditLedgerRepo) ListCreditEntries(
	_ context.Context, _ int64, _, _ int,
) ([]*CreditEntry, int, error) {
	return nil, 0, nil
}

func (m *creditLedgerRepo) ListOrgCreditEntries(
	_ context.Context, _ int64, _, _ int,
) ([]*CreditEntry, int, error) {
	return nil, 0, nil
}
func (m *creditLedgerRepo) CreateSponsorshipRequest(_ context.Context, sr *SponsorshipRequest) error {
	m.nextID++
	sr.ID = m.nextID
	cp := *sr
	m.requests[sr.ID] = &cp
	return nil
}
func (m *creditLedgerRepo) GetSponsorshipRequestByID(_ context.Context, id int64) (*SponsorshipRequest, error) {
	if r, ok := m.requests[id]; ok {
		cp := *r
		return &cp, nil
	}
	return nil, nil
}
// CancelSponsorshipRequest mirrors the repository contract: the guarded UPDATE
// and the refund are one unit, the refund runs only when the UPDATE matched one
// row, and a failed refund rolls the cancel back.
func (m *creditLedgerRepo) CancelSponsorshipRequest(ctx context.Context, id, orgID int64) error {
	r, ok := m.requests[id]
	var affected int64
	if ok && r.OrganizationID == orgID && r.Status == SRSPending && r.AdminStatus == AdminPending {
		affected = 1
	}
	if affected == 0 {
		return apperr.NotFound("sponsorship_request")
	}
	prev := *r
	r.Status, r.AdminStatus = SRSCancelled, AdminCancelled
	if in, ok := WithdrawalRefund(affected, r.OrganizationID, id, r.PurchaseID, r.CreditsUsed, r.ItemType, nil, ""); ok {
		if _, err := m.ConsumeSponsorshipCredits(ctx, in); err != nil {
			*r = prev
			return err
		}
	}
	m.cancelled[id] = true
	return nil
}
func (m *creditLedgerRepo) ActivateSponsorshipRequest(_ context.Context, id, _ int64) (*SponsorshipRequest, error) {
	r := m.requests[id]
	if r.AdminStatus != AdminPending || r.Status != SRSPending {
		return nil, apperr.Conflict("sponsorship.already_reviewed", "already reviewed")
	}
	m.activated[id] = true
	r.AdminStatus = AdminApproved
	r.Status = SRSActive
	cp := *r
	return &cp, nil
}

// UpdateSponsorshipRequestAdminStatus mirrors the repository's guarded reject:
// pending or approved and not withdrawn, refund in the same unit.
func (m *creditLedgerRepo) UpdateSponsorshipRequestAdminStatus(ctx context.Context, id int64, st AdminStatus, _ string, reviewer int64) error {
	r, ok := m.requests[id]
	if !ok {
		return apperr.Conflict("sponsorship.already_reviewed", "already reviewed")
	}
	if st == AdminApproved {
		if r.AdminStatus != AdminApproved {
			return apperr.Conflict("sponsorship.already_reviewed", "already reviewed")
		}
		return nil
	}
	if !rejectable(r) {
		return apperr.Conflict("sponsorship.already_reviewed", "already reviewed")
	}
	prev := *r
	r.AdminStatus, r.Status = AdminRejected, SRSCancelled
	if in, ok := WithdrawalRefund(1, r.OrganizationID, id, r.PurchaseID, r.CreditsUsed, r.ItemType, &reviewer, ""); ok {
		if _, err := m.ConsumeSponsorshipCredits(ctx, in); err != nil {
			*r = prev
			return err
		}
	}
	return nil
}

func ledgerService(repo *creditLedgerRepo) *Service {
	return &Service{repo: repo, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func vendorCtx() context.Context {
	return database.WithTenant(context.Background(), 5)
}

// A credit is taken once, when the request is submitted. Approving it is a
// decision, not a second purchase.
//
// Charging again on approval meant every sponsorship cost two credits, and a
// vendor who had spent their balance exactly could not be approved at all: the
// admin pressed approve and got "insufficient credits" on a request the vendor
// had already paid for.
func TestApprovalDoesNotChargeCreditsTwice(t *testing.T) {
	repo := newCreditLedgerRepo()
	svc := ledgerService(repo)

	created, err := svc.SubmitBatchSponsorshipRequests(vendorCtx(), SponsorItemProduct, []int64{77}, 10)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if len(created) != 1 {
		t.Fatalf("created %d requests, want 1", len(created))
	}
	if repo.purchase.CreditsUsed != 1 {
		t.Fatalf("after submit, credits used = %d, want 1", repo.purchase.CreditsUsed)
	}

	if _, err := svc.AdminApproveSponsorshipRequest(context.Background(), created[0].ID, ""); err != nil {
		t.Fatalf("approve: %v", err)
	}

	if repo.purchase.CreditsUsed != 1 {
		t.Fatalf("after approval, credits used = %d, want 1 — approval charged again", repo.purchase.CreditsUsed)
	}
	if !repo.activated[created[0].ID] {
		t.Fatal("approval did not activate the request")
	}
}

// A vendor who spends their balance exactly must still be approvable.
func TestVendorSpendingTheirWholeBalanceCanStillBeApproved(t *testing.T) {
	repo := newCreditLedgerRepo()
	svc := ledgerService(repo)

	created, err := svc.SubmitBatchSponsorshipRequests(vendorCtx(), SponsorItemProduct, []int64{1, 2, 3}, 10)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if repo.purchase.CreditsUsed != 3 || repo.purchase.CreditsRemainingInt() != 0 {
		t.Fatalf("after submitting 3 of 3 credits: used=%d remaining=%d",
			repo.purchase.CreditsUsed, repo.purchase.CreditsRemainingInt())
	}

	for _, sr := range created {
		if _, err := svc.AdminApproveSponsorshipRequest(context.Background(), sr.ID, ""); err != nil {
			t.Fatalf("approving request %d with an exhausted balance: %v", sr.ID, err)
		}
	}
	if repo.purchase.CreditsUsed != 3 {
		t.Fatalf("credits used = %d after approving 3 requests, want 3", repo.purchase.CreditsUsed)
	}
}

// Withdrawing a pending request gives the credit back, exactly as rejection
// does. Without this a vendor who changed their mind simply lost it.
func TestCancellingAPendingRequestRefundsTheCredit(t *testing.T) {
	repo := newCreditLedgerRepo()
	svc := ledgerService(repo)

	created, err := svc.SubmitBatchSponsorshipRequests(vendorCtx(), SponsorItemProduct, []int64{9}, 10)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if repo.purchase.CreditsRemainingInt() != 2 {
		t.Fatalf("remaining after submit = %d, want 2", repo.purchase.CreditsRemainingInt())
	}

	if err := svc.CancelSponsorshipRequest(vendorCtx(), created[0].ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if !repo.cancelled[created[0].ID] {
		t.Fatal("the request was not cancelled")
	}
	if repo.purchase.CreditsRemainingInt() != 3 {
		t.Fatalf("remaining after cancel = %d, want 3 — the credit was not refunded",
			repo.purchase.CreditsRemainingInt())
	}
}

// Cancelling somebody else's request must neither cancel it nor move credits.
func TestCancellingAnotherTenantsRequestIsRefused(t *testing.T) {
	repo := newCreditLedgerRepo()
	svc := ledgerService(repo)

	created, err := svc.SubmitBatchSponsorshipRequests(vendorCtx(), SponsorItemProduct, []int64{9}, 10)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	before := repo.purchase.CreditsUsed

	other := database.WithTenant(context.Background(), 999)
	if err := svc.CancelSponsorshipRequest(other, created[0].ID); err == nil {
		t.Fatal("another tenant cancelled this vendor's request")
	}
	if repo.cancelled[created[0].ID] {
		t.Fatal("another tenant's cancel reached the repository")
	}
	if repo.purchase.CreditsUsed != before {
		t.Fatalf("credits moved on a refused cancel: %d -> %d", before, repo.purchase.CreditsUsed)
	}
}

// A refund that fails takes the cancellation with it. Withdrawal and refund are
// one transaction (audit H1), so a vendor whose refund failed still has a
// pending request they can cancel again, instead of a cancelled request and a
// missing credit.
func TestCancelRollsBackWhenTheRefundFails(t *testing.T) {
	repo := newCreditLedgerRepo()
	svc := ledgerService(repo)

	created, err := svc.SubmitBatchSponsorshipRequests(vendorCtx(), SponsorItemProduct, []int64{77}, 10)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	repo.refundFail = true

	if err := svc.CancelSponsorshipRequest(vendorCtx(), created[0].ID); err == nil {
		t.Fatal("cancel reported success although its refund failed")
	}
	if repo.cancelled[created[0].ID] || repo.requests[created[0].ID].Status != SRSPending {
		t.Error("the request was cancelled without its refund")
	}
	if repo.purchase.CreditsUsed != 1 {
		t.Errorf("the failed refund changed the balance to %d", repo.purchase.CreditsUsed)
	}

	repo.refundFail = false
	if err := svc.CancelSponsorshipRequest(vendorCtx(), created[0].ID); err != nil {
		t.Fatalf("retrying the cancel: %v", err)
	}
	if repo.purchase.CreditsUsed != 0 {
		t.Errorf("after retry credits used = %d, want 0", repo.purchase.CreditsUsed)
	}
}

// Every movement carries a reason. A ledger row that says only "-1" is the
// counter this table replaced.
func TestEveryCreditMovementHasAReason(t *testing.T) {
	repo := newCreditLedgerRepo()
	svc := ledgerService(repo)

	if _, err := svc.SubmitBatchSponsorshipRequests(vendorCtx(), SponsorItemProduct, []int64{77}, 10); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if len(repo.reasons) == 0 {
		t.Fatal("no credit movement was recorded")
	}
	for i, reason := range repo.reasons {
		if !reason.Valid() {
			t.Errorf("movement %d carries reason %q, which the ledger will refuse", i, reason)
		}
	}
}

func (m *creditLedgerRepo) CreditTotals(context.Context, int64) (int, int, error) { return 0, 0, nil }
func (m *creditLedgerRepo) ListCreditAccounts(context.Context, string, int, int) ([]*CreditAccount, int, error) {
	return nil, 0, nil
}
func (m *creditLedgerRepo) ListPurchasesForOrg(context.Context, int64, int, int) ([]*SponsorshipPurchase, int, error) {
	return nil, 0, nil
}

// CreateSponsorshipRequestReserved mirrors the repository: request, then credit.
func (m *creditLedgerRepo) CreateSponsorshipRequestReserved(ctx context.Context, sr *SponsorshipRequest, in ConsumeCredits) error {
	if err := m.CreateSponsorshipRequest(ctx, sr); err != nil {
		return err
	}
	entityID := sr.ID
	in.EntityID = &entityID
	_, err := m.ConsumeSponsorshipCredits(ctx, in)
	return err
}

// CreateSponsorshipRequestsReserved mirrors the repository: requests, then credit.
func (m *creditLedgerRepo) CreateSponsorshipRequestsReserved(ctx context.Context, reqs []*SponsorshipRequest, in ConsumeCredits) error {
	for _, sr := range reqs {
		if err := m.CreateSponsorshipRequest(ctx, sr); err != nil {
			return err
		}
	}
	if len(reqs) == 0 {
		return nil
	}
	_, err := m.ConsumeSponsorshipCredits(ctx, in)
	return err
}

// CreateSponsorshipPurchaseWithDebit mirrors the repository: debit, then purchase.
func (m *creditLedgerRepo) CreateSponsorshipPurchaseWithDebit(ctx context.Context, p *SponsorshipPurchase, debit func(ctx context.Context, tx pgx.Tx) (*int64, error)) error {
	if debit != nil {
		paymentID, err := debit(ctx, nil)
		if err != nil {
			return err
		}
		p.SourceID = paymentID
	}
	return m.CreateSponsorshipPurchase(ctx, p)
}

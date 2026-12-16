package promo

import (
	"context"
	"testing"
)

// Audit H1/M2: a sponsorship request's reserved credit is given back once.

func TestWithdrawalRefund(t *testing.T) {
	pid := int64(7)
	zero := int64(0)
	tests := []struct {
		name     string
		affected int64
		purchase *int64
		credits  int
		want     bool
	}{
		{"the call that withdrew the request refunds", 1, &pid, 1, true},
		{"a repeated cancel matched nothing", 0, &pid, 1, false},
		{"more than one row is never a refund", 2, &pid, 1, false},
		{"no purchase, nothing reserved", 1, nil, 1, false},
		{"invalid purchase id", 1, &zero, 1, false},
		{"no credits reserved", 1, &pid, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in, ok := WithdrawalRefund(tt.affected, 5, 99, tt.purchase, tt.credits, SponsorItemOffer, nil, "n")
			if ok != tt.want {
				t.Fatalf("ok = %v, want %v", ok, tt.want)
			}
			if !ok {
				return
			}
			if !in.Refund || in.Credits != tt.credits || in.PurchaseID != pid ||
				in.Reason != CreditSponsorshipRejected || in.EntityID == nil || *in.EntityID != 99 ||
				in.EntityType != string(SponsorItemOffer) {
				t.Fatalf("unexpected movement %+v", in)
			}
			if err := in.Validate(); err != nil {
				t.Fatalf("movement does not validate: %v", err)
			}
		})
	}
}

// Every sequence of withdrawals on one request refunds its credit at most once.
func TestSponsorshipCreditRefundedAtMostOnce(t *testing.T) {
	type step struct {
		action  string // cancel | reject | approve
		wantErr bool
	}
	tests := []struct {
		name        string
		steps       []step
		wantUsed    int // credits_used on the purchase after the sequence
		wantRefunds int
	}{
		{"cancel twice", []step{{"cancel", false}, {"cancel", true}}, 0, 1},
		{"cancel three times", []step{{"cancel", false}, {"cancel", true}, {"cancel", true}}, 0, 1},
		{"reject after cancel", []step{{"cancel", false}, {"reject", true}}, 0, 1},
		{"approve after cancel", []step{{"cancel", false}, {"approve", true}}, 0, 1},
		{"reject twice", []step{{"reject", false}, {"reject", true}}, 0, 1},
		{"cancel after reject", []step{{"reject", false}, {"cancel", true}}, 0, 1},
		{"reject an approved request once", []step{{"approve", false}, {"reject", false}, {"reject", true}}, 0, 1},
		{"cancel an approved request", []step{{"approve", false}, {"cancel", true}}, 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newCreditLedgerRepo()
			svc := ledgerService(repo)
			created, err := svc.SubmitBatchSponsorshipRequests(vendorCtx(), SponsorItemProduct, []int64{77}, 10)
			if err != nil {
				t.Fatalf("submit: %v", err)
			}
			id := created[0].ID
			for i, st := range tt.steps {
				var err error
				switch st.action {
				case "cancel":
					err = svc.CancelSponsorshipRequest(vendorCtx(), id)
				case "reject":
					err = svc.AdminRejectSponsorshipRequest(context.Background(), id, "")
				case "approve":
					_, err = svc.AdminApproveSponsorshipRequest(context.Background(), id, "")
				}
				if (err != nil) != st.wantErr {
					t.Fatalf("step %d %s: err = %v, wantErr %v", i, st.action, err, st.wantErr)
				}
			}
			refunds := 0
			for _, mv := range repo.movements {
				if mv < 0 {
					refunds++
				}
			}
			if refunds != tt.wantRefunds {
				t.Errorf("refunds = %d, want %d (movements %v)", refunds, tt.wantRefunds, repo.movements)
			}
			if repo.purchase.CreditsUsed != tt.wantUsed {
				t.Errorf("credits used = %d, want %d", repo.purchase.CreditsUsed, tt.wantUsed)
			}
		})
	}
}

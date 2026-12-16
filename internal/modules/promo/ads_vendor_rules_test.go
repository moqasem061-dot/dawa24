package promo

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
)

// Audit H4, L1, L13: the vendor ad rules shared by the web form and the API.

type adRulesRepo struct {
	*mockPromoRepo
	stored    *Ad
	updated   *Ad
	submitted *AdPendingChanges
	created   *Ad
}

func (r *adRulesRepo) GetAdByID(context.Context, int64) (*Ad, error) { return r.stored, nil }
func (r *adRulesRepo) UpdateAd(_ context.Context, a *Ad) error       { r.updated = a; return nil }
func (r *adRulesRepo) CreateAd(_ context.Context, a *Ad) error       { r.created = a; return nil }
func (r *adRulesRepo) SubmitAdEditRequest(_ context.Context, _ int64, c *AdPendingChanges) error {
	r.submitted = c
	return nil
}
func (r *adRulesRepo) ListActiveSponsorshipPurchasesByOrg(context.Context, int64) ([]*SponsorshipPurchase, error) {
	return []*SponsorshipPurchase{{ID: 1, CreditsTotal: 10}}, nil
}

func adSvc(stored *Ad) (*Service, *adRulesRepo) {
	repo := &adRulesRepo{mockPromoRepo: newMockPromoRepo(), stored: stored}
	return &Service{repo: repo, log: slog.New(slog.NewTextHandler(io.Discard, nil))}, repo
}

func orgPtr(id int64) *int64 { return &id }

func storedAd(status AdminStatus) *Ad {
	return &Ad{
		ID: 9, OrganizationID: orgPtr(5), AdminStatus: status, IsActive: true, DurationDays: 7,
		StartsAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), ExpiresAt: time.Date(2026, 1, 8, 0, 0, 0, 0, time.UTC),
	}
}

func TestUpdateAdIgnoresVendorSuppliedLifecycle(t *testing.T) {
	svc, repo := adSvc(storedAd(AdminPending))
	in := &Ad{
		ID: 9, TitleAr: "جديد", IsActive: false, DurationDays: 3650, AdminStatus: AdminApproved,
		StartsAt: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	if err := svc.UpdateAd(vendorCtx(), in); err != nil {
		t.Fatal(err)
	}
	got := repo.updated
	if got == nil {
		t.Fatal("a pending ad is updated in place")
	}
	if !got.IsActive || got.DurationDays != 7 || got.AdminStatus != AdminPending ||
		!got.ExpiresAt.Equal(repo.stored.ExpiresAt) || !got.StartsAt.Equal(repo.stored.StartsAt) {
		t.Fatalf("lifecycle fields came from the caller: %+v", got)
	}
}

func TestUpdateAdOnApprovedAdGoesThroughReview(t *testing.T) {
	svc, repo := adSvc(storedAd(AdminApproved))
	in := &Ad{ID: 9, TitleAr: "نص", MediaURL: "/uploads/x.png", ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
	if err := svc.UpdateAd(vendorCtx(), in); err != nil {
		t.Fatal(err)
	}
	if repo.updated != nil {
		t.Fatal("an approved, live ad must not be rewritten without review")
	}
	if repo.submitted == nil || repo.submitted.MediaURL != "/uploads/x.png" {
		t.Fatalf("the change was not queued for review: %+v", repo.submitted)
	}
}

func TestAdTargetURLMustBeLocal(t *testing.T) {
	tests := []struct {
		url string
		ok  bool
	}{
		{"", true},
		{"/suppliers/5", true},
		{"/catalog/7#x", true},
		{"javascript:alert(1)", false},
		{"https://evil.example/x", false},
		{"//evil.example", false},
		{"/\\evil.example", false},
		{"/a\nb", false},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			svc, _ := adSvc(storedAd(AdminPending))
			err := svc.UpdateAd(vendorCtx(), &Ad{ID: 9, TitleAr: "x", TargetURL: tt.url})
			if (err == nil) != tt.ok {
				t.Fatalf("UpdateAd(%q) err = %v, want ok=%v", tt.url, err, tt.ok)
			}
			err = svc.SubmitAdEditRequest(vendorCtx(), 9, &AdPendingChanges{TargetURL: tt.url})
			if (err == nil) != tt.ok {
				t.Fatalf("SubmitAdEditRequest(%q) err = %v, want ok=%v", tt.url, err, tt.ok)
			}
			_, err = svc.CreateAd(vendorCtx(), &Ad{TitleAr: "x", MediaURL: "/u/a.png", TargetURL: tt.url})
			if (err == nil) != tt.ok {
				t.Fatalf("CreateAd(%q) err = %v, want ok=%v", tt.url, err, tt.ok)
			}
		})
	}
}

func TestVendorCannotEditAnotherOrgsOrPlatformAd(t *testing.T) {
	other := storedAd(AdminApproved)
	other.OrganizationID = orgPtr(77)
	platform := storedAd(AdminApproved)
	platform.OrganizationID = nil
	for name, ad := range map[string]*Ad{"other org": other, "platform ad (NULL org)": platform} {
		t.Run(name, func(t *testing.T) {
			svc, repo := adSvc(ad)
			if err := svc.SubmitAdEditRequest(vendorCtx(), 9, &AdPendingChanges{TitleAr: "x"}); err == nil {
				t.Error("edit request accepted")
			}
			if err := svc.UpdateAd(vendorCtx(), &Ad{ID: 9, TitleAr: "x"}); err == nil {
				t.Error("update accepted")
			}
			if repo.submitted != nil || repo.updated != nil {
				t.Error("something was written")
			}
		})
	}
}

func TestCreateAdFixesDatesAndDuration(t *testing.T) {
	svc, repo := adSvc(nil)
	in := &Ad{
		TitleAr: "x", MediaURL: "/u/a.png", IsActive: true, DurationDays: 9999,
		StartsAt: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	if _, err := svc.CreateAd(vendorCtx(), in); err != nil {
		t.Fatal(err)
	}
	c := repo.created
	if c.IsActive || c.AdminStatus != AdminPending || c.DurationDays != 30 {
		t.Fatalf("created ad = %+v", c)
	}
	if got := c.ExpiresAt.Sub(c.StartsAt); got != 30*24*time.Hour {
		t.Fatalf("run length = %v, want 30 days", got)
	}
	if time.Since(c.StartsAt) > time.Minute {
		t.Fatalf("start %v was taken from the caller", c.StartsAt)
	}
}

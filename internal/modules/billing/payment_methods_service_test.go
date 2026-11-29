package billing

import (
	"context"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
	"log/slog"
	"testing"
)

type platformMethodSpy struct {
	Repository
	calls  int
	method *PlatformPaymentMethod
}

func (r *platformMethodSpy) SavePlatformPaymentMethod(_ context.Context, pm *PlatformPaymentMethod) error {
	r.calls++
	r.method = pm
	return nil
}

func TestPlatformMethodValidationAndIntegratedAccountFields(t *testing.T) {
	for _, provider := range []string{"unknown", "STRYVE", "bank;delete", ""} {
		repo := &platformMethodSpy{}
		svc := NewService(repo, slog.Default())
		if err := svc.SavePlatformPaymentMethod(context.Background(), &PlatformPaymentMethod{ID: "manual_test", Name: i18n.New("وسيلة", "Method"), ProviderType: provider}); err == nil || repo.calls != 0 {
			t.Fatalf("provider %q accepted", provider)
		}
	}
	repo := &platformMethodSpy{}
	svc := NewService(repo, slog.Default())
	pm := &PlatformPaymentMethod{ID: "wallet", Name: i18n.New("محفظة", "Wallet"), ProviderType: "wallet", PhoneNumber: "01012345678", BankName: "unexpected", AccountNumber: "unexpected", IsActive: true, IsCheckoutEnabled: true}
	if err := svc.SavePlatformPaymentMethod(context.Background(), pm); err != nil {
		t.Fatal(err)
	}
	if repo.method.Kind != "integrated" || repo.method.PhoneNumber != "" || repo.method.BankName != "" || repo.method.AccountNumber != "" {
		t.Fatal("integrated method retained account fields")
	}
	if err := svc.SavePlatformPaymentMethod(context.Background(), &PlatformPaymentMethod{ID: "fake_builtin", Kind: "integrated", Name: i18n.New("مزيف", "Fake"), ProviderType: "bank"}); err == nil {
		t.Fatal("new arbitrary integrated method accepted")
	}
}

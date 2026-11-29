package pages

import (
	"bytes"
	"context"
	"github.com/moqasem061-dot/dawa24/internal/modules/billing"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
	"strings"
	"testing"
	"time"
)

func TestCheckoutRendersOnlyConfiguredMethods(t *testing.T) {
	archived := time.Now()
	methods := []*billing.PlatformPaymentMethod{
		{ID: "wallet", IsActive: true, IsCheckoutEnabled: false},
		{ID: "cod", IsActive: true, IsCheckoutEnabled: false},
		{ID: "old", IsActive: true, IsCheckoutEnabled: true, ArchivedAt: &archived},
		{ID: "instapay", ProviderType: "instapay", Name: i18n.New("تحويل", "Transfer"), IsActive: true, IsCheckoutEnabled: true},
	}
	var out bytes.Buffer
	if err := CustomerCheckout(&commerce.Cart{Items: []*commerce.CartItem{{Quantity: 1}}}, nil, &billing.Wallet{}, methods, nil, "en", "ltr").Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	html := out.String()
	for _, id := range []string{"wallet", "cod", "old"} {
		if strings.Contains(html, `value="`+id+`"`) {
			t.Fatalf("unavailable method %s rendered", id)
		}
	}
	if !strings.Contains(html, `value="instapay"`) {
		t.Fatal("available method missing")
	}
	if got := checkoutDefaultMethod(methods, &billing.Wallet{}, nil, false); got != "instapay" {
		t.Fatalf("default=%s", got)
	}
}

func TestAdminPaymentMethodsGroupedAndProtected(t *testing.T) {
	methods := []*billing.PlatformPaymentMethod{
		{ID: "wallet", Name: i18n.New("محفظة", "Wallet"), ProviderType: "wallet", PhoneNumber: "account-canary", IsActive: true},
		{ID: "manual", Name: i18n.New("تحويل", "Transfer"), ProviderType: "bank", IsActive: true},
	}
	var out bytes.Buffer
	if err := adminSettingsPaymentTab(methods, "en").Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	html := out.String()
	for _, want := range []string{"Manual methods", "Integrated methods", "/manual/delete"} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %s", want)
		}
	}
	for _, bad := range []string{"account-canary", "/wallet/delete", "openEditMethodModal({ id: &#34;wallet"} {
		if strings.Contains(html, bad) {
			t.Fatalf("integrated control or field exposed: %s", bad)
		}
	}
}

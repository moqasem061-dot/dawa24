package billing

import (
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"strings"
	"unicode/utf8"
)

func (p *PlatformPaymentMethod) Integrated() bool {
	return p != nil && (builtinProvider(p.ID) != "" || p.Kind == "integrated")
}
func (p *PlatformPaymentMethod) AvailableForCheckout() bool {
	return p != nil && p.ArchivedAt == nil && p.IsActive && p.IsCheckoutEnabled
}
func (p *PlatformPaymentMethod) AvailableForDeposit() bool {
	return p != nil && p.ArchivedAt == nil && p.IsActive && p.IsDepositEnabled
}

func (p *PlatformPaymentMethod) Normalize() error {
	if p == nil {
		return invalidPlatformMethod()
	}
	p.ID = strings.ToLower(strings.TrimSpace(p.ID))
	if p.ID == "" || utf8.RuneCountInString(p.ID) > 64 || p.Name.IsEmpty() {
		return invalidPlatformMethod()
	}
	for _, ch := range p.ID {
		if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '_' || ch == '-') {
			return invalidPlatformMethod()
		}
	}
	if provider := builtinProvider(p.ID); provider != "" {
		if p.ProviderType != "" && p.ProviderType != provider {
			return invalidPlatformMethod()
		}
		p.Kind = "integrated"
		p.ProviderType = provider
		p.IsDepositEnabled = false
	} else {
		if p.Kind != "" && p.Kind != "manual" {
			return invalidPlatformMethod()
		}
		p.Kind = "manual"
		switch p.ProviderType {
		case "bank", "instapay", "wallet", "card", "cash":
		default:
			return invalidPlatformMethod()
		}
	}
	p.ScopeFieldsToProvider()
	return nil
}

func builtinProvider(id string) string {
	switch id {
	case "wallet":
		return "wallet"
	case "cod":
		return "cash"
	case "stryve":
		return "stryve"
	}
	return ""
}
func invalidPlatformMethod() error {
	return apperr.Validation("payment_method.invalid", "بيانات وسيلة الدفع أو نوع المزود غير صالحة. Invalid payment method or provider type.", nil)
}

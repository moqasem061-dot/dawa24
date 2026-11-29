package pages

import (
	"context"
	"github.com/moqasem061-dot/dawa24/internal/modules/billing"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
)

type stryveInvoicesKey struct{}
type stryveAlternativesKey struct{}
type stryveNumberSettingsKey struct{}

func WithStryveNumberSettings(ctx context.Context) context.Context {
	return context.WithValue(ctx, stryveNumberSettingsKey{}, true)
}
func stryveNumberSettings(ctx context.Context) bool {
	enabled, _ := ctx.Value(stryveNumberSettingsKey{}).(bool)
	return enabled
}

func WithStryveAlternatives(ctx context.Context, methods []*billing.PlatformPaymentMethod) context.Context {
	return context.WithValue(ctx, stryveAlternativesKey{}, methods)
}

func stryveAlternatives(ctx context.Context) []*billing.PlatformPaymentMethod {
	methods, _ := ctx.Value(stryveAlternativesKey{}).([]*billing.PlatformPaymentMethod)
	return methods
}

func stryveAlternativeName(ctx context.Context, method, lang string) string {
	for _, candidate := range stryveAlternatives(ctx) {
		if candidate != nil && candidate.ID == method {
			return candidate.Name.Get(i18n.Lang(lang))
		}
	}
	return i18n.T(lang, "supplierpay.buyer.saved_alternative")
}

func WithStryveInvoices(ctx context.Context, invoices []supplierpay.Invoice) context.Context {
	return context.WithValue(ctx, stryveInvoicesKey{}, invoices)
}
func stryveInvoices(ctx context.Context) []supplierpay.Invoice {
	invoices, _ := ctx.Value(stryveInvoicesKey{}).([]supplierpay.Invoice)
	return invoices
}

func stryveInvoiceMap(ctx context.Context) map[int64]supplierpay.Invoice {
	byShipment := map[int64]supplierpay.Invoice{}
	for _, invoice := range stryveInvoices(ctx) {
		byShipment[invoice.ShipmentID] = invoice
	}
	return byShipment
}

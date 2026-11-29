package pages

import (
	"github.com/moqasem061-dot/dawa24/internal/modules/billing"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
)

func checkoutHasMethod(methods []*billing.PlatformPaymentMethod, id string) bool {
	for _, method := range methods {
		if method.AvailableForCheckout() && method.ID == id {
			return true
		}
	}
	return false
}

func checkoutDefaultMethod(methods []*billing.PlatformPaymentMethod, wallet *billing.Wallet, cart *commerce.Cart, stryveAvailable bool) string {
	if checkoutHasMethod(methods, "wallet") && wallet != nil && (cart == nil || wallet.AvailableBalance.Minor() >= CartTotal(cart).Minor()) {
		return "wallet"
	}
	if checkoutHasMethod(methods, "cod") {
		return "cod"
	}
	for _, method := range methods {
		if !method.AvailableForCheckout() || method.ID == "wallet" || (method.ID == "stryve" && !stryveAvailable) {
			continue
		}
		return method.ID
	}
	return ""
}

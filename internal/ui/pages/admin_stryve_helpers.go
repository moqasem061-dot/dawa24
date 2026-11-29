package pages

import "github.com/moqasem061-dot/dawa24/internal/shared/i18n"

func adminStryveChange(lang, action string) string {
	keys := map[string]string{
		"supplierpay.connection.connect":           "supplierpay.change.connected",
		"supplierpay.connection.replace_requested": "supplierpay.change.replace_requested",
		"supplierpay.connection.pending_cancelled": "supplierpay.change.pending_cancelled",
		"supplierpay.connection.pending_applied":   "supplierpay.change.pending_applied",
		"supplierpay.connection.disconnected":      "supplierpay.change.disconnected",
		"supplierpay.admin.suspended":              "supplierpay.admin.suspend",
		"supplierpay.admin.unsuspended":            "supplierpay.admin.unsuspend",
	}
	key := keys[action]
	if key == "" {
		key = "supplierpay.admin.connection_change"
	}
	return i18n.T(lang, key, []any{}...)
}

func adminSignalOutcome(lang, outcome string) string {
	switch outcome {
	case "bad_signature", "weak_fields", "unknown_reference", "amount_mismatch", "unknown_token", "rate_limited":
		tr := i18n.T
		return tr(lang, "supplierpay.signal."+outcome)
	default:
		return i18n.T(lang, "supplierpay.signal.checked")
	}
}

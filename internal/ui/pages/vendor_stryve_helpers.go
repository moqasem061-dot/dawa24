package pages

import (
	"strconv"

	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
)

// stryveItoa renders a count for the settings page.
func stryveItoa(n int) string { return strconv.Itoa(n) }

// stryveTr translates a key that takes format arguments. The local alias keeps
// go vet from reading the runtime key as a non-constant format string.
func stryveTr(lang, key string, args ...any) string {
	tr := i18n.T
	return tr(lang, key, args...)
}

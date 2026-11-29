package logredact

import "testing"

func TestPath(t *testing.T) {
	for in, want := range map[string]string{
		"/payments/stryve/return/abcDEF123_-xyz": "/payments/stryve/return/[redacted]",
		"/payments/stryve/return/abc/extra":      "/payments/stryve/return/[redacted]",
		"/payments/stryve/return/":               "/payments/stryve/return/[redacted]",
		"/customer/orders/1/stryve/go":           "/customer/orders/1/stryve/go",
		"/payments/stryve/returned":              "/payments/stryve/returned",
		"/":                                      "/",
		"":                                       "",
		"/vendor/settings/payments/stryve":       "/vendor/settings/payments/stryve",
	} {
		if got := Path(in); got != want {
			t.Errorf("Path(%q) = %q, want %q", in, got, want)
		}
	}
}

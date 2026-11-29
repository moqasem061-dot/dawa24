// Package logredact removes secrets that travel in request paths from anything
// that is logged or stored about a request.
//
// The Stryve return URL carries a per-invoice token in its path
// (/payments/stryve/return/{token}). Whoever holds the token can make the server
// re-check that invoice, so it must not reach request logs, panic logs or the
// error tracker (SEC-008). It is a leaf package so both httpx and errtrack can
// use it.
package logredact

import "strings"

// Redacted replaces a secret path segment.
const Redacted = "[redacted]"

// prefixes are the paths whose next segment is a secret.
var prefixes = []string{
	"/payments/stryve/return/",
	"/webhooks/stryve/",
}

// Path returns p with any secret segment replaced. Other paths are returned
// unchanged. Whatever follows the first segment after the prefix is dropped too.
func Path(p string) string {
	for _, prefix := range prefixes {
		if strings.HasPrefix(p, prefix) {
			return prefix + Redacted
		}
	}
	return p
}

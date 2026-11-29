// Package stryve is the client for Stryve's supplier payment API.
//
// Every call goes to the single base URL configured in STRYVE_BASE_URL, with no
// redirects followed, a 10 second timeout and a 64 KB response cap. A response is
// a failure unless it is JSON with success == true. The package never logs
// bodies, headers, tokens, credentials or full mobile numbers.
//
// Modules reach it through the Client interface, so tests use the fake server
// in package fake. See specs/003-stryve-supplier-payments/contracts/stryve-outbound.md.
package stryve

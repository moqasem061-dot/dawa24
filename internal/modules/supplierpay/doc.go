// Package supplierpay lets a buyer pay each accepted supplier shipment through
// Stryve, straight from the buyer's Stryve account to the supplier's own.
// Dawa24 never holds the money.
//
// The module owns the Postgres schema "supplierpay": connections and encrypted
// credential versions, invoices and their events, refunds, buyer numbers and
// lookup attempts. It imports only shared/ and platform/ packages; commerce,
// notifications, identity and the UI reach it through the ports in ports.go,
// wired in cmd/server. See docs/modules/supplierpay.md.
package supplierpay

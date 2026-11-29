# Contract: Website routes (templ UI)

All routes sit behind the existing session, CSRF double-submit (all non-GET),
`stryvegate.RequireEnabled` where noted, and an RBAC page permission (route guard test).
IDs in URLs are `public_id` UUIDs. Responses never contain credentials, tokens, Stryve
raw bodies or another organization's data.

## Supplier (vendor)

| Method | Path | Permission | Behaviour |
|---|---|---|---|
| GET | /vendor/settings/payments/stryve | vendor.payment_integration.manage | Status card: connected/off/suspended/disconnected, masked client ID, connected by/at, last ok/error, open invoice count. Form fields are always empty (write-only). |
| POST | /vendor/settings/payments/stryve | same | Connect or replace: client_id, client_secret, signing_key (labelled "Secret Key / المفتاح السري" as in the Stryve portal) (each ≤256 chars, trimmed), **current_password**, **totp_code** (required when the user has MFA). Step-up checked first (5 failures / 15 min → locked 15 min). Runs the connection test (token + signed check-status probe, fail-closed) server-side; saves only on success. First connect → active now. Replace or reconnect → pending, effective in 24 h. Alerts all managers in-app + email. 303 back with a bilingual flash. Rate limit 5 attempts / 10 min / org. Form fields use `autocomplete="off"` and are never re-rendered with values. |
| POST | /vendor/settings/payments/stryve/pending/cancel | same | Cancels a pending replace (no step-up needed: it only keeps the current destination). Alerts all managers. |
| POST | /vendor/settings/payments/stryve/toggle | same | status active ↔ off. |
| POST | /vendor/settings/payments/stryve/disconnect | same | Needs step-up. Refused with explanation if open invoices exist; `cancel_unpaid=1` + confirmation cancels unpaid invoices first. Alerts all managers. |
| POST | /vendor/settings/payments/stryve/callback | same | Creates or replaces the Dawa24 callback address (User Story 8). Needs step-up. Shows the full URL **once** in a copy box on the next page (POST → 303 → GET with a one-time flash, `Cache-Control: no-store`), with the help text "Paste this into Callback URL in your Stryve supplier portal. Only if you do not already use Stryve's callback for your own website." Old address stops working at once. Alerts all managers. |
| POST | /vendor/settings/payments/stryve/callback/remove | same | Clears the callback address. Alerts all managers. |
| POST | /vendor/orders/{shipment}/stryve/refunded | vendor.order.update | Marks refund_due → refunded with optional reference (≤100). |
| POST | /vendor/orders/{shipment}/stryve/check | vendor.order.view | Re-check now (60 s cooldown per invoice). |

## Buyer (customer, and suppliers buying)

| Method | Path | Permission | Behaviour |
|---|---|---|---|
| POST | /customer/orders/{shipment}/stryve/pay | pharmacy.order.create (buyer) | Validates invoice belongs to the buyer org and is awaiting_payment; resolves mobile number (research R10); if number needed → 303 to number page; else 303 to `/go`. |
| GET | /customer/orders/{shipment}/stryve/go | same | Re-validates the stored URL (https, allowlisted host, no userinfo, no fragment). Renders `<a data-href=… href=…>` and a nonce'd script that reads `data-href` and calls `location.assign` (URL never inside script text). `Referrer-Policy: no-referrer`, `Cache-Control: no-store`. |
| GET/POST | /customer/payments/stryve/number | same | Shows/sets the branch's Stryve mobile number; POST checks it with Stryve (rate-limited); not a Stryve user → shows Stryve sign-up link (validated host). |
| POST | /customer/orders/{shipment}/stryve/method | buyer order create | Only own needs_connection invoice with no remote ID; atomically switch this shipment to another enabled method, preserving all others. |
| GET | /payments/stryve/return/{token} | any signed-in user of the buyer org | Looks up the hashed token; verifies Stryve's signed query values (contracts/stryve-inbound.md); triggers a check; 303 to the order page. Unknown/foreign token → neutral page, no detail. Never sets paid by itself. Path redacted and query string dropped in request logs; `Referrer-Policy: no-referrer`. |

## Server to server (no session)

| Method | Path | Auth | Behaviour |
|---|---|---|---|
| POST | /webhooks/stryve/{callback_token} | token hash + Stryve signature | contracts/stryve-inbound.md §2. Exempt from CSRF and session by exact prefix only; rate-limited; neutral answers; never sets paid. |
| POST | /customer/orders/{shipment}/stryve/check | buyer order view | Re-check now (cooldown). |
| POST | /customer/orders/{shipment}/stryve/refund-not-received | buyer order view | Flags refund as disputed; alerts admin. |

Checkout: existing POST /customer/checkout accepts `payment_method=stryve` only when the
server-side rule holds (platform on, every supplier active and unsuspended). The checkout
page explains why Stryve is unavailable, per supplier.

## Admin

| Method | Path | Permission | Behaviour |
|---|---|---|---|
| GET | /admin/payments/stryve | platform.payment.stryve.manage | Platform switch, connections list (no secrets; shows pending replaces with their effective time), recent connection changes, invoices list with filters (supplier, buyer, status, date, order number), refunds due/disputed, recent failures. |
| POST | /admin/payments/stryve/switch | same | Sets `stryve.enabled`; audited. |
| POST | /admin/payments/stryve/connections/{org}/suspend | same | reason {ar,en} required; audited. |
| POST | /admin/payments/stryve/connections/{org}/unsuspend | same | audited. |
| POST | /admin/payments/stryve/invoices/{id}/check | same | Re-check now. |
| POST | /admin/payments/stryve/invoices/{id}/amount-review/clear | same | Clears `amount_review` after the admin confirmed the amount with the supplier; reason required; audited. |

The admin page also lists recent `callback_receipts` (failed/suspicious signals, per supplier) without raw data.
| GET/POST | /admin/settings?tab=payment_methods (existing, extended) | platform.setting.update | Grouped Manual / Integrated; archive instead of delete when used; before/after audit. |

## Notifications (in-app, bilingual)

`supplierpay.payment_opened` (buyer), `supplierpay.paid` (buyer + supplier),
`supplierpay.invoice_cancelled` (buyer), `supplierpay.refund_due` (buyer + supplier),
`supplierpay.connection_changed` (all supplier managers, in-app + email: connected,
replace requested with effective time, replace cancelled, replace applied, disconnected),
`supplierpay.refunded` (buyer), `supplierpay.connection_failing` (supplier + admin),
`supplierpay.refund_disputed` (admin), `supplierpay.amount_mismatch` (admin),
`supplierpay.callback_changed` (all supplier managers, in-app + email). Bodies contain order/shipment numbers and amounts
only — never links to Stryve (the Pay button lives on Dawa24's own page).

Number settings: the same GET/POST `/customer/payments/stryve/number` without an invoice query lets an authorized buyer change a remembered number for one owned, branch-accessible branch. No provider lookup occurs there; confirmation is cleared and Pay rechecks it. With `?invoice={public_invoice_uuid}`, the page checks the typed number using that owned awaiting invoice's supplier connection and can show a validated signup link. GET pages never initiate a lookup.

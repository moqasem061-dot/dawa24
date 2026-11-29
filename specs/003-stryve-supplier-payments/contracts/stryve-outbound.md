# Contract: Calls Dawa24 makes to Stryve (outbound)

> **Updated 2026-11-29 to Stryve's supplier-integration docs**
> (`https://portal-staging.getstryve.app/docs/supplier-integration`), which supersede the
> Bruno export and PDF below where they differ:
> - `STRYVE_BASE_URL` = origin **plus `/api/v1`** (staging:
>   `https://portal-staging.getstryve.app/api/v1`); paths below are relative to it.
> - Every call is **JSON** (`Content-Type: application/json`), all values sent as strings.
> - `transaction_time` / `timestamp` are **UTC** `YmdHis`; `amount` is EGP with two
>   decimals (`1500.00`), signed exactly as sent.
> - Create answers **201**; a retry with the same `supplier_reference` answers 200 with
>   the existing `redirect_url` and **no `invoice_id`** (we look it up by reference and
>   require the same amount); a non-payable existing invoice answers 403.
> - Check-status returns `amount`; a different amount never becomes paid and alerts the
>   admin once. Statuses: `paid` (only paid), `pending`, `overdue`, `processing`,
>   `waiting_settlement` (not paid yet, normal schedule), `partially_paid`, `rejected`,
>   `cancelled` (recorded as `remote_<status>` for admins).
> - Cancel: `"Invoice cancelled successfully"` / `"Invoice already cancelled"`; 403 when it
>   can no longer be cancelled.
> - `send-for-signup` on a registered number answers `success:false` "User is already
>   registered" (shown to the buyer as "account not ready for payments").
> - Return signs `amount,paid,supplier_reference,stryve_invoice_id,transaction_time`;
>   callback (JSON) signs `amount,paid,supplier_reference,transaction_time`. We require
>   exactly these lists (contracts/stryve-inbound.md).

Source: Stryve "Suppliers Payment Integration v1.1" (Bruno export shared by the owner).
Base URL: env `STRYVE_BASE_URL` only. All calls server-side, 10 s timeout, no redirects
followed, body ≤64 KB, per-connection breaker, per-connection rate limiter **and one global
limiter across all connections** (research R4: Stryve's 60/min may be counted per server IP).
Every response's `X-RateLimit-Remaining` is read; at ≤5, or on 429, all calls pause until the
next minute (honour `Retry-After` when present).

| Call | Request | Success | Our handling |
|---|---|---|---|
| Token | `POST /oauth2/token` multipart: clientId, clientSecret, grantType=client_credentials | 200 `{accessToken, expiresIn, tokenType}` | Cache encrypted per connection; refresh once on 401. 400 → `credentials_rejected`. |
| Create invoice | `POST /payments/invoices/create` multipart: supplier_reference (`D24-<shipment>-<8 random>`), amount, transaction_time (YmdHis, Africa/Cairo), description, return_url, signed_field_names=`supplier_reference,amount,transaction_time`, signature. **mobile_number is not sent**: the invoice is created at acceptance, before the buyer's number is looked up (FR-051), so the buyer types their own login on Stryve's page | 200 `{success, invoice_id, redirect_url}` | Store id + URL after host validation. 403 Invalid signature → `signature_rejected` (connection flagged). |
| Check status | `POST /payments/invoices/check-status` form: invoice_id (or supplier_reference), timestamp, signed_field_names, signature | 200 `{success, invoice_id, status: paid|pending}` | Accept only if `invoice_id` equals ours; `paid` → paid. Unknown status → no change, logged code. |
| Cancel | `POST /payments/invoices/cancel` form: invoice_id, timestamp, signed fields, signature | **Not documented**: Stryve's v1.1 cancel examples are copies of check-status | Cancelled **only** when the answer has `success == true` **and** a follow-up check-status no longer says `pending` (if it says `paid` → paid then refund_due). Anything else → stays `awaiting_payment` with `cancel_requested_at` set (data-model), retried with backoff (1/5/15/60 min), admin alert after 5 failures; the Pay button is hidden from the first attempt. Pin the real answer in a contract test once Stryve confirms it (research R18). |
| Check number | `POST /payments/check-number` multipart: mobile_number | 200 `{is_stryve_user}` | Buyer-number flow only (R10): confirms the buyer has a Stryve account before sending them to pay; the number is not passed to the invoice. |
| Sign-up link | `POST /payments/send-for-signup` multipart: mobile_number | 200 `{return_url}` | Host-validated, shown to that buyer only. |

Signature (research R3, to be confirmed by Stryve): `base64(HMAC-SHA256(signing_key,
"name1=value1,name2=value2,..."))` in `signed_field_names` order. Verified per supplier by
the connection test probe.

Response rule: **every answer is a failure unless the body is JSON with `success == true`**,
whatever the HTTP status. Connection-test probe outcomes are listed in research R3 (fail
closed).

Errors mapped to our codes (never surfacing Stryve bodies to users or logs):
`stryve_unavailable` (timeout/5xx/breaker open), `credentials_rejected` (400/401 on token),
`signature_rejected` (403 Invalid signature), `rate_limited` (429 or local limiter),
`unexpected_response` (anything else).

Logging: method, path, status, duration, connection id, our code. Never: headers,
bodies, tokens, mobile numbers (last 3 digits allowed), URLs with query strings.

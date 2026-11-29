# Research: Pay Suppliers With Stryve

Phase 0 of the plan. Each item: Decision, Rationale, Alternatives considered.
Repo facts come from `tmp/plan/stryve_context.md` (survey of the codebase on 2026-11-29).

## R1. Where the feature lives (module boundaries)

**Decision**: A new bounded context `internal/modules/supplierpay` (Postgres schema
`supplierpay`) owns connections, invoices, buyer numbers and refunds. The Stryve HTTP
client is infrastructure in `internal/platform/stryve`. Commerce, ERP, notifications and
the UI reach supplierpay only through ports wired in `cmd/server`.

**Rationale**: Payments-to-suppliers is its own lifecycle (invoice states, polling,
refunds) and must not leak into commerce. AGENTS.md rule 5 forbids module-to-module
imports, so commerce exposes a `ShipmentTxHook` (already exists) and supplierpay exposes
small interfaces; the composition root adapts them, as it does for the wallet payer.
A provider-neutral module name keeps the door open for another provider later.

**Alternatives**: Put it in `billing` (rejected: billing invoices are per order and
manual; mixing two invoice concepts confuses both). Put it in `commerce` (rejected:
grows the busiest module and couples order code to an external provider).

## R2. Credential encryption at rest

**Decision**: New `internal/platform/secretbox`: AES-256-GCM, random 96-bit nonce per
encryption, associated data = `supplierpay.connection:<organization_id>:<field>` so a
ciphertext cannot be moved to another row or field. Keys come from env
`SECRETS_ENCRYPTION_KEYS` (comma list `v1:<base64 32 bytes>,v2:...`) and
`SECRETS_ACTIVE_KEY_ID`. **Production reads the keys from a file instead**:
`SECRETS_ENCRYPTION_KEYS_FILE` (a docker secret, mode 0400, same format); when the file
variable is set the plain variable must be empty, and the value is never logged or kept
in `.env` backups (security review SEC-005). Each ciphertext stores its key id. Startup
fails fast if Stryve is enabled and the active key is missing, not 32 bytes, or
duplicated. A CLI command `dawa24-cli secrets rotate` re-encrypts all rows to the active
key (rotation, FR-008).

**Rationale**: The repo has no reversible encryption today (ERP keys are one-way HMAC,
which cannot work for credentials we must send). AES-GCM is in the Go standard library,
authenticated, and the AAD binding stops row-swapping attacks. Keys outside the database
mean a database dump alone reveals nothing (FR-005).

**Alternatives**: pgcrypto in SQL (rejected: key would travel in SQL text and appear in
`pg_stat_statements`/logs). An external KMS (rejected for now: Hostinger VPS has none;
the key-id design allows moving to one later). Storing plaintext like the gateway key
(rejected: violates FR-005).

## R3. Stryve request signing (format CONFIRMED by Stryve's PDF guide v1.1)

> **Update 2026-11-29**: Stryve's PDF guide confirms the format below exactly. Key = the
> supplier's **"Secret Key"** from the Stryve portal (third credential, separate from the
> client secret). Official vector, verified locally: key
> `eBku994pzjcHaLCqpmvnneDMxDf3LdBi`, data
> `supplier_reference=TEST123,amount=150000,transaction_time=20230820144312` →
> `obBnn2lRDvRvtdBkOLvtjHMK1dEb1riThYponQU6pWY=`. Pin it in signer_test.go. The probe
> below stays, now only to prove each supplier's key, not the format. Label the form field
> "Secret Key / المفتاح السري".

**Decision**: Each supplier enters three values: client ID, client secret, and signing
key (the owner confirmed Stryve provides a signing key per supplier). Signatures are
computed by one isolated function: `base64(HMAC-SHA256(signingKey, data))` where `data`
is the signed fields joined as `name=value` with commas, in the order of
`signed_field_names` (the CyberSource "Secure Acceptance" convention that Stryve's field
names follow). **The connection test proves the format live**: after getting a token it
sends a signed `check-status` for a random reference that cannot exist. Outcomes
(security review SEC-004, **fail closed**):
- 403 with message "Invalid signature" → `signature_rejected`, nothing saved.
- A recognised "not found" answer (non-2xx 4xx other than 401/403, or 200 with
  `success:false`, with a JSON body) → **pass**, credentials saved.
- 200 with `success:true` → impossible for a random reference → `unexpected_response`.
- Timeout, 5xx, non-JSON, breaker open → `stryve_unavailable` ("couldn't verify, try
  later"), nothing saved.
The exact "not found" status/body is confirmed against Stryve's test environment during
implementation and pinned in a contract test.

**Rationale**: Stryve's document shows the field list and HMAC-SHA256 but not the key or
string format. Its sample signatures do not match its sample secrets under the common
formats (tested locally: comma `name=value`, `&`, plain concatenation, comma and pipe
joins, base64 and hex, with client secret and client ID as key), so the samples were
made with other credentials. A live check at connect time turns this unknown into a
verified fact per supplier, and keeps the format in one place if Stryve answers
differently.

**Alternatives**: Try several formats automatically (rejected: sending repeated
signed requests with guesses is noisy and could trip Stryve's security). Use the client
secret as the key (kept as a fallback only if Stryve confirms it; the form then hides the
third field).

**Open with Stryve (tracked, not blocking build)**: exact signed-string format, and
whether `transaction_time`/`timestamp` must be within a time window (we send Africa/Cairo
`YmdHis` of the moment of the call).

## R4. Calling Stryve safely (outbound HTTP)

**Decision**: `internal/platform/stryve.Client` interface with a real client and a fake.
Real client: base URL only from env `STRYVE_BASE_URL` (https required outside dev,
validated at startup), dedicated `http.Client` with 10s total timeout, TLS 1.2+, no
redirects followed, response body capped at 64 KB, JSON decode into fixed structs,
circuit breaker per supplier connection (copy `platform/gateway/breaker.go` pattern).
Token cache per connection in memory (and encrypted in DB so restarts do not re-auth),
refreshed on 401 once, and proactively 1 day before `expiresIn` ends (Stryve issues
1-year tokens). Rate limits, two layers (FR-021):
- **Global** token bucket across all connections: 60 requests/minute,
  of which 15/minute are reserved for buyer-initiated calls (owner decision, 2026-11-29,
  resolving T047's conflict with the earlier 50/10 design). Reason: Stryve's sample token
  is a client-credentials token with an empty `sub`, and Laravel-style throttling then
  counts per IP, so all suppliers calling from our one server may share one 60/minute.
- **Per connection**: the same 60 (45 background + 15 buyer), so one busy supplier cannot
  take the whole global budget alone beyond what Stryve allows it.
- Every answer's `X-RateLimit-Remaining` is read: at ≤5, or on any 429, all calls pause
  until the next minute (`Retry-After` honoured when present).
If Stryve confirms the limit is per client, the global layer can be raised by config
(`STRYVE_GLOBAL_RPM`); the per-connection layer stays.

**Rationale**: Security constitution 6.2 forbids outbound calls to user-supplied URLs
(SSRF); following redirects could leak the bearer token to another host. Caps and
timeouts keep a slow Stryve from hurting checkout (FR-048).

**Alternatives**: A shared outbound HTTP wrapper for the whole repo (good idea, out of
scope; noted for later).

## R5. Getting the buyer to Stryve without loosening CSP

**Decision**: "Pay with Stryve" is a POST form (CSRF-protected) to
`/customer/orders/{shipment}/stryve/pay`. The server checks permission and state, gets
or refreshes the Stryve `redirect_url`, validates it (https, host equals the host of
`STRYVE_BASE_URL` or an explicit `STRYVE_PAY_HOSTS` allowlist, no userinfo, no
credentials in the URL), and answers **303 to a local page**
`/customer/orders/{shipment}/stryve/go` that renders a plain `<a href>` to Stryve plus an
automatic navigation via a nonce'd script (`location.assign`). The URL reaches the script
only through a `data-href` attribute (templ-escaped) that the script reads; it is never
concatenated into script text (SEC-007). Before rendering, the URL is re-parsed with
`net/url`: scheme `https`, host in the allowlist, no userinfo, fragment dropped. No
iframe, no browser call to Stryve, no CSP change.

**Rationale**: CSP has `form-action 'self'`, and Chrome applies form-action across
redirects of a form POST, so a POST that 302s to Stryve would be blocked. A top-level
navigation from a link is not restricted. `safeLocalRedirect` is local-only by design,
so Stryve gets its own strict host check (FR-017).

**Alternatives**: Add Stryve to `form-action` (rejected: loosens CSP for the whole site).
Iframe Stryve (rejected: clickjacking surface, needs frame-src change, and Stryve sends
`X-Frame-Options: DENY`).

## R6. Return URL and confirming payment

**Decision**: `return_url` = `APP_BASE_URL + /payments/stryve/return/{token}` where
`{token}` is a random 128-bit, single-purpose, per-invoice value stored hashed. The
return handler (GET, behind the normal session, idempotent) only enqueues/does a
`check-status` for that invoice and then redirects locally to the order page. Paid state
is set only from a `check-status` answer whose `invoice_id` equals ours and status is
`paid` (FR-019). Unknown token → generic "nothing to do" page, same response time
(no enumeration). The request logger redacts `/payments/stryve/return/*` to
`/payments/stryve/return/[redacted]` (SEC-008). Every Stryve answer is a failure unless
`success == true`, whatever the HTTP status (SEC-009).

**Rationale**: The return visit is attacker-controllable; using an opaque token instead
of the invoice ID avoids exposing IDs and stops one buyer probing another's invoices.

**Alternatives**: Put the shipment ID in the URL (rejected: enumerable).

## R7. Amount exactness

**Decision**: Invoice amount = `order_shipments.total_amount` at the moment of acceptance
(goods + that supplier's shipping), copied into `supplierpay.invoices.amount
NUMERIC(14,2)` inside the acceptance transaction. Sent to Stryve as a plain decimal
string from `money.Amount` (two decimals). Stryve's status answer carries no amount, so
amount integrity is enforced at creation; if a future Stryve answer carries an amount,
a mismatch blocks `paid` and raises an admin alert (FR-047).

## R8. Exactly one invoice per shipment

Owner clarification (2026-11-29): check-status may include optional
`supplier_reference` and `redirect_url`. Adoption requires **both**, an exact
reference match, a recorded prior create timeout, and a validated payment URL.
Missing/invalid fields keep the invoice preparing and alert supplier/admin.
Ordinary checks by our stored invoice ID do not require these optional fields.

**Decision**: Inside the acceptance transaction (via commerce `ShipmentTxHook`) insert
`supplierpay.invoices` in state `preparing`, guarded by a partial unique index on
`shipment_id` over non-cancelled rows, with `ON CONFLICT DO NOTHING`. The Stryve call happens **after commit** in
a River job keyed by invoice ID (unique job), so acceptance never waits on Stryve
(FR-013) and concurrent accepts create one row (SC-009). `supplier_reference` =
`D24-<shipment_number>-<8 random base32 chars>`, generated once in the acceptance
transaction and never changed (SEC-006). A retried create first looks the reference up
with `check-status`; an existing Stryve invoice is adopted **only** if a previous create
attempt for this row timed out (recorded) and the reference matches exactly; any other
hit raises an admin alert and leaves the invoice in `preparing`.

**Alternatives**: Call Stryve inside the acceptance transaction (rejected: holds DB locks
over network calls and fails acceptance when Stryve is down).

## R9. Background re-checks

**Decision**: River periodic job every minute selects due invoices (`next_check_at <=
now()`, status `awaiting_payment`) with `FOR UPDATE SKIP LOCKED`, limited per connection
by the rate limiter; schedule: +5 min for the first hour, +1 h until 48 h, +24 h until
90 days, then stop (`next_check_at = NULL`). Buyer/supplier/admin "check now" sets
`next_check_at = now()` with a per-invoice 60 s cooldown.

## R10. Buyer Stryve number lookup without leaking

**Decision**: Lookups happen **only when the buyer presses "Pay with Stryve"**, never at
acceptance (SEC-003); checkout shows one line: "When you pay with Stryve, we check your
branch or account phone with Stryve to find your Stryve account." Order: remembered
number for the buyer branch → branch phone → ordering user's phone → ask. Only numbers
matching `^01[0125][0-9]{8}$` after normalisation are ever sent. The number is passed to
Stryve at call time and stored only in `supplierpay.buyer_numbers`, never on the invoice
(SEC-002). Lookups run with the **supplier's** connection (Stryve's
`check-number` is authenticated per supplier), only for the buyer's own numbers or one
they type, rate-limited 10 per buyer branch per hour and 3 typed numbers per 10 minutes.
Results are stored per buyer branch, never shown to suppliers, never logged with the
full number (log last 3 digits). Egyptian mobile numbers normalised to `01XXXXXXXXX`.

**What the number is used for**: only to confirm the buyer has a Stryve account before
sending them to Stryve's page, and to offer sign-up when they do not. It is **not** sent in
the create call (`mobile_number` there is optional pre-fill), because the invoice is
created at acceptance, before the buyer presses Pay; the buyer logs in on Stryve's page.
Re-creating the invoice just to pre-fill the number is rejected (two Stryve invoices for
one shipment).

## R11. ERP API exposure

**Decision**: Add an optional `payment` object at the **end** of each sales and purchase
order in the ERP order shape: `{"provider":"stryve","status":"awaiting_payment",
"paidAt":null,"invoiceRef":"D24-...","refundDue":null}`, `null` when the shipment does
not use Stryve. Field order stays a wire contract, so it is appended last. A payment state
change bumps the order's "changed" marker so `state=changed` returns it (FR-031).

## R12. Payment methods section cleanup

**Decision**: Add `kind` (`manual`|`integrated`) and `archived_at` to
`billing.platform_payment_methods`; built-in rows `wallet`, `cod`, `stryve` are
`integrated` and cannot be deleted or have account fields. Validate `provider_type`
server-side. Audit every write with before/after via `database.WriteAudit`. Delete of a
method used by any order archives instead. Checkout renders wallet only if its row is
checkout-enabled (template and `planCheckout` share one list). Replace
`IsPrepaidPaymentMethod` with "settled" derived from actual payment state. Update
assistant dataset enums. All messages bilingual.

## R13. Switches

**Decision**: `internal/platform/stryvegate` mirrors `erpgate`: deployment switch
`STRYVE_ENABLED` (env) AND runtime flag `stryve.enabled` (feature_flags, seeded off).
When off: checkout hides Stryve, acceptance creates no invoice, supplier settings show
"Stryve is not available", but open invoices keep being checked and paid (FR-033).
Per-supplier admin suspension is a column on the connection, not a flag.

## R14. Legal/commercial question

The question "may a marketplace create invoices with each supplier's own credentials"
is a business decision for the company owner, not engineering (owner, 2026-11-29). The
build proceeds against Stryve's test environment; production enablement waits on that
answer (tracked in quickstart go-live checklist).

## R15. Payment link validity

Confirmed by the owner (2026-11-29): Stryve's payment link stays valid until the invoice
is paid or cancelled. We still re-validate the stored `redirect_url` host on every use.

## R16. Changing where suppliers get paid (security review SEC-001)

**Decision**: Connecting, replacing and disconnecting Stryve are **payout-destination
changes** and get extra protection:
1. **Step-up**: the form asks for the user's current password, plus a TOTP code when the
   user has MFA on. Verified server-side (new `identity.Service.VerifyPassword`, existing
   `VerifyMFA`); 5 failures in 15 minutes lock the form for 15 minutes.
2. **24-hour hold on replace**: new credentials are saved as a *pending* version with
   `effective_at = now() + 24h`. Until then, new invoices use the current credentials.
   Any owner/admin of the supplier can cancel the pending change. First-time connect has
   no hold (there is no previous destination to divert from). Reconnect after any
   previous connection also waits 24 hours and stays disconnected until promotion.
   Disconnect takes effect
   immediately for new orders (it only stops payments; it cannot divert them).
3. **Alerts**: every connect/replace/cancel-change/disconnect notifies all supplier users
   holding `vendor.payment_integration.manage` in-app **and by email** (existing
   `mailer.SendNotification`), and appears in the admin Stryve page "recent changes".
4. **Admin freeze**: admins can freeze a connection (no new invoices, pending change
   blocked) while investigating; this is the existing "suspend" with reason.

**Rationale**: A stolen supplier session would otherwise redirect every buyer's payment
to an attacker's Stryve account. The hold and alerts give the real owner a day to notice.

## R18. Gaps in Stryve's document (analysis 2026-11-29)

Checked line by line against the v1.1 Bruno export. Decisions where the document is
silent or inconsistent; each has a question for Stryve in the quickstart go-live list.
- **Cancel answer undocumented** (its examples are copies of check-status): cancelled only
  on `success == true` plus a follow-up check that is no longer `pending`; otherwise keep
  retrying with `cancel_requested_at` set (data-model).
- **Rate limit scope unknown**: global + per-connection limiter (R4).
- **Amount format**: examples use whole numbers (`10`, `2000`); we send two decimals
  (`10.00`). Because `amount` is signed, the first real create on each connection is
  watched: `signature_rejected` there marks the connection "needs attention" and alerts the
  supplier and admin (the probe in R3 does not sign `amount`).
- **Status values**: only `paid` and `pending` are documented; any other value → no change,
  logged code, admin-visible.
- **Encodings**: token, create, check-number and send-for-signup are multipart; check-status
  and cancel are `application/x-www-form-urlencoded`.

## R19. Payment signals: signed return and callback (User Story 8)

Source: Stryve PDF guide v1.1 ("Redirection from Stryve", "Callback from Stryve").

**Decision**: Both are **check triggers only**. Paid is still set only by R17's rule.
1. **Verification (one function, `stryve.VerifySignal`)**: rebuild
   `name=value,...` from the `signed_field_names` the message carries, HMAC with the
   connection's current secret key (and, for 24 h after a replace, the previous one),
   constant-time compare with `signature`. The field list must contain `amount`, `paid`,
   `supplier_reference`, `transaction_time` and one of `stryve_reference` /
   `stryve_invoice_id` (the guide names it both ways; accept either, require one);
   anything less → rejected (stops "sign only `paid`" attacks). Unknown extra fields are
   allowed in the list but never used.
2. **Return link**: Stryve appends GET params (`success`, `amount`, `paid`,
   `transaction_time`, `supplier_reference`, `stryve_invoice_id`, `signed_field_names`,
   `signature`) to our `/payments/stryve/return/{token}`. The handler verifies them; valid
   and `supplier_reference` equals the token's invoice → immediate check; invalid → still
   the normal check (the buyer is ours), counted as a bad signal. The request logger drops
   the whole query string for this path (extends SEC-008). The response sends
   `Referrer-Policy: no-referrer`.
3. **Callback endpoint**: `POST /webhooks/stryve/{callback_token}`. The token is 256-bit
   random per connection, stored as SHA-256 hash on `supplierpay.connections`, shown in
   full only once when created (copy box), replaceable (old hash removed at once). No
   session, outside CSRF (exact path prefix exemption only), body cap 64 KB, accepts
   form or JSON, rate limit 120/min per token and 300/min per IP, always answers a neutral
   `200 {"ok":true}` after verification or `400 {"ok":false}` with no detail. It never
   stores the raw body (`invoice` may contain buyer data); it parses only the signed
   fields, logs one `callback_receipts` row (connection, signature_ok, invoice_id, outcome),
   then enqueues the same check as "Check now" (60 s cooldown dedupes replays). Behind
   stryvegate; a suspended connection still accepts callbacks (open invoices stay checked).
4. **Amount**: if a valid signal's `amount` differs from the invoice amount (compared as
   exact decimals; Stryve sends whole numbers like `150000`), alert admin and do not let
   that signal trigger paid; the next check-status still runs, and paid then requires an
   admin review flag cleared (FR-054). Amount format question remains (R18).
5. **Paid flag**: `paid=0` signals only refresh status; they never cancel or fail an
   invoice.

**Alternatives**: Trust the signed callback as proof of payment (rejected: a leaked
secret key would let anyone mark invoices paid; check-status keeps one source of truth).
Make the callback mandatory (rejected: one callback URL per Stryve account, suppliers with
their own website integration cannot give it to us).

## R17. Things the executing model must not change

- Do not add Stryve or any host to the CSP; do not add iframes.
- Do not call Stryve from the browser or from inside a database transaction.
- Do not log request bodies, headers, Stryve responses, tokens, credentials or full
  mobile numbers.
- Do not mark an invoice paid from anything except a `check-status` answer for our
  `stryve_invoice_id` with `success == true` and `status == "paid"`.
- Do not store the buyer mobile number anywhere except `supplierpay.buyer_numbers`.
- Do not use `database.AsSystem` outside the jobs and admin repositories named in the plan.

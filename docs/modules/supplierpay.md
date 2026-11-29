# Supplier payments with Stryve (module `supplierpay`)

Buyers pay each accepted supplier shipment with Stryve, straight from the buyer's
Stryve account to the supplier's own Stryve account. Dawa24 never holds money.
The design lives in `specs/003-stryve-supplier-payments/` (plan, research,
data-model, contracts, quickstart); this page is the short form a reader of the
code needs. Where they differ, the spec folder wins until this page is updated.

## Entities

Schema `supplierpay` (all tenant tables have row-level security and an isolation test):

- `connections`: one per supplier organization. `status` is `active`, `off` or
  `disconnected`; an admin can suspend (`admin_suspended_at` + bilingual reason).
- `credential_versions`: the encrypted client ID, client secret, signing key and cached
  token, one row per version, `state` = `pending`, `current` or `retired`. The only
  place ciphertext lives.
- `invoices`: one per Stryve-paid shipment. No personal data (no buyer mobile number).
- `invoice_events`: append-only history of every status change, our codes only.
- `refunds`: created when a paid shipment is cancelled, rejected or returned.
- `buyer_numbers`: the buyer branch's Stryve mobile number. Visible to the buyer
  organization and admins only, never to suppliers.
- `lookup_attempts`: rate limiting and abuse audit (last 3 digits only), kept 30 days.

Platform pieces: `internal/platform/secretbox` (AES-256-GCM, key ring, AAD),
`internal/platform/stryve` (HTTP client, signer, limiter, breaker, fake),
`internal/platform/stryvegate` (deployment switch + `stryve.enabled` flag).

## Invoice state machine

```
preparing ──create ok──▶ awaiting_payment ──check: paid──▶ paid
    │                         │                              │
    │ shipment cancelled      │ shipment cancelled            │ shipment cancelled /
    ▼                         ▼ (Stryve cancel ok)            ▼ rejected / returned
 cancelled                cancelled                       refund_due ──supplier marks──▶ refunded
                              │ Stryve says paid while cancelling
                              └──────────────▶ paid ──▶ refund_due

needs_connection ──supplier reconnects──▶ preparing
    │ shipment cancelled / buyer switches the shipment to another method
    ▼
 cancelled
```

Final states: `cancelled`, `refunded`. Every transition writes `invoice_events` and an
audit entry.

## Invariants

- Paid only from a `check-status` answer for our `stryve_invoice_id` with
  `success == true` and `status == "paid"`.
- One non-cancelled invoice per shipment (partial unique index plus a unique job).
- No Stryve call inside a database transaction; acceptance never waits on Stryve.
- Credentials and tokens exist in plaintext only in memory during one call; never in
  logs, pages, exports, notifications, audit rows or errors.
- Every ciphertext's associated data is
  `supplierpay.connection:<organization_id>:<column>:<credentials_version>`.
- The buyer's mobile number lives only in `supplierpay.buyer_numbers`, looked up only
  after the buyer presses Pay.
- Changing where a supplier is paid (connect, replace, disconnect) needs the user's
  password (and a TOTP code when MFA is on). A replace waits 24 hours as a pending
  version; reconnect after a disconnect also waits 24 hours and remains disconnected
  until promotion. Pending reconnect credentials survive the purge job. Every change
  alerts all supplier managers in-app and by email.
- The browser never contacts Stryve except by top-level navigation to an allowlisted
  https host. No CSP change.
- `database.AsSystem` appears only in `postgres/jobs_repo.go` and `postgres/admin_repo.go`,
  each call with a justification comment.

## Configuration

Acceptance stores the shipment total and current credential version in the same
transaction as its unique create job. The job holds an encrypted return token,
bound by AAD to supplier and invoice; only its hash is stored on the invoice.
Invoices accepted after disconnect wait in `needs_connection` and resume atomically
when pending reconnect credentials are promoted after their hold. Switched-off and
suspended suppliers still honor an existing Stryve choice. The create/check/cancel workers, buyer flow, refunds, admin oversight and signed signals are implemented; real-Stryve verification (T106) is still outstanding.

`STRYVE_ENABLED`, `STRYVE_BASE_URL`, `STRYVE_PAY_HOSTS`, `STRYVE_GLOBAL_RPM`,
`SECRETS_ENCRYPTION_KEYS` (development), `SECRETS_ENCRYPTION_KEYS_FILE` (production, a
docker secret), `SECRETS_ACTIVE_KEY_ID`. See `.env.example`. Startup fails if Stryve is
enabled and the keys or URL are invalid, or if both key variables are set.

Key rotation: add the new key to the ring, make it active, run `cli secrets rotate --dry-run` then `cli secrets rotate`; keep old keys until no credential row or queued create job references them (details in docs/security/SECURITY_DATABASE_AND_SECRETS.md). Threat notes: credentials/callback tokens/signatures are secrets and never logged; signals never prove payment; only check-status with a verified amount settles.

Rate limits default to 60/minute globally and per connection, reserving 15 for
buyer calls (owner decision 2026-11-29). Server and worker share rolling budgets
and upstream pauses through Redis; each maintains an in-memory fallback during outages.

## Known gaps (tracked in the spec, not blocking the build)

Signed-string format, Stryve's "not found" answer for the probe, the cancel answer,
the rate-limit scope and the production base URL still need confirmation against Stryve's test
environment (research R3, R18). Whether Dawa24 may use supplier credentials is the
company owner's go-live decision (research R14).

## Buyer numbers and payment views (2026-11-29)

Only pressing Pay starts automatic number lookup. Resolution tries normalized, deduplicated remembered → branch → ordering-user numbers, then asks. Each provider lookup reserves a suffix-only receipt under the buyer branch lock: at most10 automatic/hour and3 typed/10min. Full numbers live only in buyer_numbers and are never joined into supplier/ERP/exports. Typed confirmation and signup use the invoice supplier's credentials; signup hosts use STRYVE_PAY_HOSTS too. GET number/go make no lookup, and go requires a confirmed branch number. Wallet payment settings can change the saved number without calling the provider; this clears confirmation.

Supplier order list/detail shows status, amount, reference and paid date from an explicit safe projection. Check uses the own-supplier shipment and shared cooldown. Invoice changes mark ERP acknowledgements via a composition port and migration270; the purchase response shape is awaiting the owner decision recorded in HANDOFF.md.

## Cancellation and refunds (2026-11-29)

Commerce shipment/order/API/negotiation transitions and disconnect-with-cancel flag the owned invoice and enqueue a unique cancellation job in the same transaction. Pay blocks immediately. The worker preserves credential versions while needed, calls Stryve outside transactions, and cancels locally only after successful cancellation plus a matching cancelled status or an authoritative not-found follow-up. A matching paid response wins even if cancel failed, then creates an exact full-shipment refund due. A never-attempted create can cancel locally; an attempted create with no discoverable remote ID stays blocked/retrying and alerts rather than risking a late orphan invoice. The in-flight create may still persist its remote ID while cancellation is pending, allowing the cancel worker to close it.

Supplier refund recording is limited to the owning supplier and100-character reference; buyer non-receipt reporting is limited to the owning/branch-accessible buyer and an already reported refund. Repeated actions are idempotent. Disputes stay flagged for the platform team. Every transition appends event/audit records, updates ERP change tracking and recomputes the combined order status under the parent lock. This records evidence of supplier refunds; Dawa24 does not transfer the money itself.

Signed return/callback signals are check triggers, never settlement evidence. Verification uses the received field order and requires amount, paid, supplier reference, transaction time and a signed invoice ID. Values decode once; previous signing keys remain usable for 24 hours after replacement, and cleanup preserves that grace. A valid amount mismatch flags the invoice and blocks paid transitions (including cancel races) until an admin clears it with a reason and audit. Callback receipts contain only outcome, ownership IDs and an optional IP hash; retention is 90 days. Callback requests have no session/cookie and are bounded to 64 KiB, 120/min per token and 300/min per IP, with Redis and a bounded local shadow.

Callback settings require step-up, store only a 256-bit token hash, revoke the old token immediately on replacement/removal and alert managers. The full URL is flashed once after a 303 through a two-minute server-memory entry bound to actor, organization and session. A restart or routing to another server may lose the flash; replace the URL if this occurs. No plaintext callback URL is stored in the database or logs. Admin overview shows safe suspicious-signal outcomes and outstanding amount reviews.

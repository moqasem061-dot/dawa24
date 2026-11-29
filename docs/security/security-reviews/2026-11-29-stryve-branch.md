# Security review - Stryve supplier payments, whole branch (T107)

Date: 2026-11-29. Scope: all changed and untracked files of feature 003 (platform/stryve, secretbox,
stryvegate, logredact, supplierpay module and postgres, composition ports, UI handlers/pages, migrations
265-270, worker jobs, CLI `secrets rotate`, httpx CSRF/Locale/log changes, ERP `payment` field, docs).
Method: manual self-review of the diff and new files plus the real-Postgres/Redis test suites; builds on the
earlier checkpoint reviews (plan, tasks, US1, US2). The `/speckit-security-review-branch` command is not
available in this environment, so this document is the T107 deliverable.

Result: **no Critical and no High findings. Nothing needed fixing.** Two Low items and two informational notes below.

## Checked and found sound

| Area | Evidence |
|---|---|
| Secrets / leaks | Credentials, signing key, tokens: AES-GCM with AAD bound to org/field/version; `Credentials` and `SignalKey` redact in slog/%v. Canary test (vendor, buyer, ERP, notifications, e-mail, audit, slog, credential columns, callback URL, signal signature) passes. No real Stryve credentials or the Bruno/PDF files are in the tree. |
| Logging | `logredact.Path` applied in Logger, Recover and Error for `/payments/stryve/return/` and `/webhooks/stryve/`; queries not logged. Webhook stores outcome and IP hash only, never body, signature or query (receipts test). |
| CSRF | The exemption is the exact prefix `/webhooks/stryve/` (tests: `/webhooks/stryve`, `/webhooks/stryveevil/x`, vendor callback settings route all still 403). Every buyer/vendor/admin POST is CSRF-tested. |
| Webhook scope | Mounted on the root router outside session/tenant middleware; POST only; neutral JSON answers; no cookies; 64 KB cap; 120/min per token and 300/min per IP (Redis plus in-process fallback); unknown token and bad signature both answer 400. |
| Signature | HMAC-SHA256 over the received `signed_field_names` order, constant-time compare, required fields (amount, paid, supplier_reference, transaction_time, an invoice id), duplicate/odd names rejected, single decode, previous key only inside its 24 h window. |
| Settlement | A signal never marks paid: it only queues the normal check (60 s cooldown, 20 identical callbacks give one job). Amount compared as exact integer minor units; mismatch sets `amount_review`, which blocks paid until an audited admin clear with a reason. No float in the feature. |
| IDOR | Buyer routes resolve the invoice by public UUID within the actor's org and bound branch; vendor routes by shipment within the supplier org; return token is hashed, single-use, owner-bound; admin routes need `platform.payment.stryve.manage`. Access-matrix tests cover other buyer, other supplier, no permission, admin, anonymous. |
| RLS / AsSystem | AsSystem appears only in jobs_repo, admin_repo, webhook_repo (token-hash lookup, unknown-token receipt), composition people port and the operator CLI rotation, each with a justification comment. Every new table has RLS plus a cross-tenant isolation test (`callback_receipts` included). |
| Outbound | HTTPS only outside dev, no redirects, 10 s timeout, 64 KB response cap, pay-host allowlist for the buyer hop, `success==true` rule, shared rate budget and breaker. |

## Findings

- **L1 (Low) unsalted IP hash.** `callback_receipts.source_ip_hash` is a plain SHA-256 of the client IP; the IPv4
  space can be brute-forced by anyone who reads the table. Receipts are tenant/admin only and expire after 90 days.
  Follow-up: HMAC with a server key.
- **L2 (Low) receipt and limiter flooding.** Each unknown-token request writes a small receipt and adds a key to the
  10,000-entry in-process limiter map; a many-IP flood could fill the map for one minute (the per-IP cap of 300/min
  makes this need 33+ addresses) and refuse a legitimate callback, which Stryve can retry and which the return flow
  and periodic checks cover. Follow-up: write unknown-token receipts only on a sample and key the token limiter after
  token resolution.
- **I1 (info)** The callback URL is a bearer secret for triggering checks only; leaking it cannot change an invoice.
- **I2 (info)** Real-Stryve behaviour (return/callback field names, cancel answer) is unverified until T106.

No Critical/High, so no code change was made for T107.

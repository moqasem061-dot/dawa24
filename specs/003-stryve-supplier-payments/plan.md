# Implementation Plan: Pay Suppliers With Stryve

**Branch**: `003-stryve-supplier-payments` | **Date**: 2026-11-29 (rev. 2, security review folded in) | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/003-stryve-supplier-payments/spec.md`

> **For the model executing this plan**: read the "Executor guide" section first. Every
> decision below is final unless marked OPEN. If something here conflicts with the code
> you find, stop and report it instead of improvising.

## Summary

Buyers pay each accepted supplier shipment with Stryve, straight from the buyer's Stryve
account to the supplier's own Stryve account; Dawa24 never holds money. A new
`supplierpay` module stores each supplier's Stryve credentials encrypted (new AES-GCM
`secretbox`, key file, rotation), protects payout-destination changes (step-up auth,
24-hour hold, alerts), creates one invoice per accepted shipment after the acceptance
transaction commits, sends the buyer to Stryve through a CSP-safe local hop, and confirms
payment only from Stryve's own status answer. Admins get a platform switch, per-supplier
suspension and invoice oversight; the existing payment methods section is reorganised and
its audit/archive/consistency gaps fixed. The ERP API gains an additive `payment` field.

Owner input (2026-11-29): Stryve's payment link stays valid until paid or cancelled; a
signing key exists per supplier and each supplier enters it; whether Dawa24 may use
supplier credentials is the company owner's call (go-live gate, not a build gate).
Security review: [2026-11-29-stryve-plan.md](../../docs/security/security-reviews/2026-11-29-stryve-plan.md)
— SEC-001…SEC-009 are all resolved in this revision (see "Security review resolution").

## Technical Context

**Language/Version**: Go 1.26 (module `github.com/moqasem061-dot/dawa24`)

**Primary Dependencies**: chi, templ, pgx v5, River; stdlib `crypto/aes`, `crypto/cipher`,
`crypto/hmac`, `crypto/rand`, `net/url`. **No new third-party dependency.**

**Storage**: PostgreSQL 18; new schema `supplierpay` (RLS); changes to
`billing.platform_payment_methods`, `platform_admin.feature_flags`

**Testing**: table-driven unit tests; repository integration tests on real Postgres;
isolation tests per table; handler tests; fake Stryve HTTP server (`httptest`); a
browser check for CSP

**Target Platform**: Linux containers (Hostinger VPS: server + worker + Postgres + Redis)

**Project Type**: Go modular monolith (server-rendered templ UI + ERP REST API)

**Performance Goals**: acceptance adds one INSERT, no network; pay redirect < 1 s on
Dawa24's side; paid visible ≤ 1 min after the buyer returns

**Constraints**: Stryve 60 req/min per supplier account; no CSP change; no secrets in any
output; works when Stryve is down

**Scale/Scope**: hundreds of suppliers, thousands of invoices/day; 7 user stories, 51 FRs

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | How |
|---|---|---|
| I. Money is exact | PASS | `money.Amount` + `NUMERIC(14,2)`; amount copied in the acceptance tx (R7). |
| II. Arabic first | PASS | All UI, flash, notification, email and error texts `{ar,en}`; RTL-first. |
| III. AI behind capabilities | N/A | No AI. External-dependency fallback (security constitution 6.2) met: Stryve down → other methods, retries, acceptance unaffected. |
| IV. Tenants isolated | PASS | RLS + explicit org filters + isolation test per table; `AsSystem` only in the jobs and admin repo (listed below). |
| V. Module boundaries | PASS | New module; ports wired in `cmd/server`; platform packages import no module. |
| VI. Small files, safe migrations | PASS* | Expand-only migrations 265–267 with `.down.sql`; *400-line limit waived by the owner, still split by concern. |
| VII. Platform is source of truth | PASS | Payment-methods behaviour fixes recorded in `docs/modules/billing.md`. |
| Sec. 4.1 secrets | PASS | Keys from a file in production, fail-fast validation, documented. |
| Sec. 5.1/5.2 CSP, CSRF, redirects | PASS | No CSP change; CSRF on every POST; separate Stryve host allowlist (R5). |
| Sec. 6.2 SSRF | PASS | Base URL from env; no redirects followed (R4). |
| Sec. 10 new external boundary | PASS | Plan security review done (2026-11-29); run the branch review after implementation. |

Post-design re-check: all PASS.

## Project Structure

### Documentation (this feature)

```text
specs/003-stryve-supplier-payments/
├── spec.md                 what and why (51 FRs, 10 SCs)
├── plan.md                 this file — how, in order
├── research.md             R1–R17 decisions with reasons (R17 = do-not list)
├── data-model.md           tables, columns, state machine
├── contracts/ui-routes.md  every website route, permission, behaviour
├── contracts/erp-api.md    the additive `payment` field
├── contracts/stryve-outbound.md  every call to Stryve and its handling
├── quickstart.md           tests that must exist + manual E2E + go-live checklist
└── checklists/requirements.md
```

### Source Code (repository root)

```text
internal/platform/secretbox/          AES-256-GCM key ring, AAD, encrypt/decrypt, rotation
internal/platform/stryve/             Client interface, HTTP client, signer, limiter,
                                      breaker, fake server for tests
internal/platform/stryvegate/         STRYVE_ENABLED + feature flag stryve.enabled, RequireEnabled
internal/platform/config/stryve.go    STRYVE_ENABLED, STRYVE_BASE_URL, STRYVE_PAY_HOSTS,
                                      SECRETS_ENCRYPTION_KEYS[_FILE], SECRETS_ACTIVE_KEY_ID
internal/modules/supplierpay/
  domain.go                           statuses, transitions, check schedule, reference format
  connection_service.go               connect / replace (pending) / cancel / promote /
                                      toggle / disconnect / suspend; probe; alerts
  invoice_service.go                  OnShipmentAccepted, create worker logic, PayLink,
                                      Check, Cancel, order payment-status derivation
  refund_service.go                   due / refunded / disputed
  buyer_number_service.go             lookup at pay time, rate limits, normalisation
  ports.go                            ShipmentReader, StepUpVerifier, Notifier, Mailer,
                                      Auditor, Clock, StryveClientFactory
  repository.go                       interfaces
  postgres/                           SQL; AsSystem ONLY in jobs_repo.go and admin_repo.go
  jobs/                               create_invoice, recheck (periodic), promote_pending,
                                      purge_retired_credentials
internal/modules/identity/            + Service.VerifyPassword(ctx, userID, password) error
internal/modules/billing/             payment methods: kind, archive, audit, validation
internal/modules/commerce/            hook registration only (accept, cancel, reject,
                                      return paths incl. negotiation, admin, ERP)
internal/modules/erp/http/order_shape.go  append `payment` last
internal/ui/                          vendor settings, buyer pay/go/number/return,
                                      admin Stryve page, payment methods page, checkout
cmd/server/  cmd/worker/  cmd/cli/    wiring, jobs, `secrets rotate`
db/migrations/265_supplierpay_schema.{up,down}.sql
db/migrations/266_payment_methods_kind.{up,down}.sql
db/migrations/267_stryve_feature_flag.{up,down}.sql
docs/modules/supplierpay.md (new), docs/modules/billing.md, docs/modules/commerce.md,
docs/security/SECURITY_DATABASE_AND_SECRETS.md, .env.example,
deploy/hostinger/.env.production.example, deploy/hostinger/docker-compose.yml
```

**Structure Decision**: existing modular-monolith layout; one new module plus three
platform packages, wired in `cmd/server` and `cmd/worker`.

## Executor guide

### 0. Before writing code
1. Read, in order: `AGENTS.md`, `docs/security/security_constitution.md`, this plan,
   `research.md` (especially R17), `data-model.md`, the three contracts, `quickstart.md`,
   `docs/modules/commerce.md`, `docs/modules/billing.md`.
2. Read these to copy patterns (do not reinvent): `internal/platform/erpgate/`
   (switch), `internal/platform/gateway/breaker.go` (breaker),
   `internal/platform/turnstile/` (small client + mock), `internal/modules/erp/keys.go`
   (constant-time compare), `internal/platform/database/audit.go` (WriteAudit),
   `cmd/worker/erp.go` (periodic River job), `internal/ui/erp_order_decision.go`
   (`ShipmentTxHook` usage), `internal/ui/redirect_security.go`.
3. Windows dev machine: before Go commands run
   `$env:GOTMPDIR='F:\gotmp'; $env:TMP='F:\gotmp'; $env:TEMP='F:\gotmp'` (C: is full).
4. Do not commit unless the owner asks.

### 1. Build order (each step ends green: `go build ./...` + its tests)

| # | Step | Done when |
|---|---|---|
| 1 | `secretbox` (key ring, AAD, key file, rotation helpers) + config validation | Unit tests: round trip; wrong AAD fails; tampered ciphertext fails; unknown key id fails; key file overrides env; short/duplicate keys fail startup. |
| 2 | Migrations 265–267 | Up/down apply on a fresh DB; isolation tests for every `supplierpay` table. |
| 3 | `platform/stryve` client + signer + limiter + breaker + fake server | Contract tests against the fake for all six calls; `success != true` is failure; no redirects; 64 KB cap; 10 s timeout; signer test vectors. |
| 4 | `stryvegate` + flag + RBAC permissions (`vendor.payment_integration.manage`, `platform.payment.stryve.manage`) | Route guard test passes; gate returns 404 when off. |
| 5 | Supplier connection (service + vendor UI): step-up, probe (fail closed), pending 24 h, cancel, promote job, toggle, disconnect, alerts in-app + email | Payout change tests from quickstart pass; canary leak test covers these pages. |
| 6 | Invoice lifecycle: accept hook (all four accept paths) → `preparing` row in tx; create job; recheck job; cancel on cancel/reject/fail; refund due on cancel/return after paid | Concurrency test (one invoice), Stryve-down test, money exactness test, reference test. |
| 7 | Buyer flow: checkout option + server rule, pay → number → go → Stryve, return handler, check buttons, order/shipment status display, order payment_status derivation | Forged return test, redirect host test, buyer-number privacy test, browser CSP check. |
| 8 | Refunds: supplier marks refunded, buyer "not received" | State machine tests. |
| 9 | Admin Stryve page: switch, connections (pending changes), suspend/unsuspend, invoices, refunds, failures, re-check | Admin actions audited; no secrets rendered (canary). |
| 10 | Payment methods section cleanup (R12) | Audit before/after; archive-not-delete; checkout list = server list; prepaid wording fixed; assistant enums updated. |
| 11 | ERP API `payment` field + `state=changed` bump + OpenAPI + `/documentation` page + Postman regen | ERP spec tests and Postman test pass; field appended last. |
| 11b | Payment signals (User Story 8, research R19, contracts/stryve-inbound.md): migration 268, `stryve.VerifySignal`, signed return verification, callback endpoint with per-connection token, supplier callback settings, admin amount-review + signal list | Signal tests: valid → check only; bad signature / weak field list / foreign reference / unknown token → no change, neutral answer; amount mismatch → alert + `amount_review`; replay → one check per minute; no raw body or query in logs; isolation test for `callback_receipts`. |
| 12 | Docs + env examples + compose (key file as docker secret) | Docs list every new env var and the rotation command. |
| 13 | Full verification (below) and branch security review | Everything green; review has no High/Critical. |

### 2. Invariants (must hold in code and be tested)
- Paid only from `check-status` for our `stryve_invoice_id`, `success == true`,
  `status == "paid"` (R6, R17).
- One non-cancelled invoice per shipment (partial unique index + unique River job).
- No Stryve call inside a DB transaction; acceptance never waits on Stryve.
- Credentials and tokens exist in plaintext only in memory during one call; never in
  logs, pages, exports, notifications, audit, errors.
- Buyer mobile number only in `supplierpay.buyer_numbers`; looked up only after the buyer
  presses Pay.
- Payout destination changes require step-up; replace waits 24 h; every change alerts all
  supplier managers.
- Browser never contacts Stryve except by top-level navigation to an allowlisted https host.
- `AsSystem` only in `supplierpay/postgres/jobs_repo.go`, `admin_repo.go` and
  `webhook_repo.go` (token-hash lookup only), each call with a justification comment.
- Signed return values and callbacks only trigger a check; they never set paid (R19).
  `amount_review = true` blocks paid until an admin clears it.

### 3. Verification (all must pass before reporting done)
```powershell
go build ./...
go vet ./internal/platform/secretbox/... ./internal/platform/stryve/... ./internal/platform/stryvegate/... ./internal/modules/supplierpay/... ./cmd/...
go test ./internal/platform/... ./internal/modules/supplierpay/... ./internal/modules/billing/... ./internal/modules/commerce/... ./internal/modules/erp/... ./internal/modules/identity/...
go test ./internal/ui/ -run 'Stryve|Payment|Checkout|RouteGuard|ERP'
go test ./cmd/...
go test ./test/ -run 'Boundaries|CSP|Markup|Isolation'
```
Then the manual E2E in `quickstart.md` against Stryve's test environment, then
`/speckit-security-review-branch`.

### 4. OPEN items (do not block the build; defaults are set)
- Signed-string format: **confirmed** by Stryve's PDF guide (R3); pin its official
  test vector in signer_test.go.
- Stryve's "not found" answer for the probe: pin the observed status/body in a test.
- Legal permission to use supplier credentials: owner (go-live gate).
- Production base URL and pay hosts: owner obtains from Stryve.

## Security review resolution

| Finding | Resolution | Where |
|---|---|---|
| SEC-001 payout change | Step-up, 24 h hold on replace, alerts in-app + email, admin freeze | research R16, data-model `credential_versions`, ui-routes |
| SEC-002 buyer number visible to supplier | Removed from invoices; only in `buyer_numbers`; explicit supplier column lists | research R10, data-model |
| SEC-003 lookup before consent | Lookup only at Pay; checkout notice; format check | research R10 |
| SEC-004 probe fails open | Fail-closed outcome table | research R3 |
| SEC-005 key in env | `SECRETS_ENCRYPTION_KEYS_FILE` (docker secret) in production | research R2 |
| SEC-006 guessable reference | Random suffix; strict adoption rule | research R8, data-model |
| SEC-007 URL in script | `data-href` + re-parse | research R5, ui-routes |
| SEC-008 token in logs | Path redaction | research R6, ui-routes |
| SEC-009 success:false | `success == true` rule | research R6, stryve-outbound |

## Complexity Tracking

| Violation | Why Needed | Simpler Alternative Rejected Because |
|---|---|---|
| New platform crypto package | Credentials must be recoverable and protected at rest | One-way hashing cannot send credentials; plaintext violates FR-005 |
| Credential versions (pending/current/retired) | 24 h hold on payout changes; open invoices stay checkable after a replace | A single credential row cannot hold old and new destinations at once |

# Tasks: Pay Suppliers With Stryve

**Input**: Design documents from `/specs/003-stryve-supplier-payments/`
**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: REQUIRED. quickstart.md lists the tests that must exist (secret leak canary,
forged return, isolation, concurrency, Stryve-down, signer vectors, money exactness,
redirect host, payout change, buyer-number privacy, probe fail-closed, reference, log
redaction). Write each story's tests first and see them fail.

**Organization**: by user story (spec.md US1–US7), so each story can be built and tested
on its own after the Foundational phase.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: can run in parallel (different files, no dependency on an unfinished task)
- **[Story]**: US1…US7 from spec.md
- Paths are repository-relative (repo root `F:\dawa24`, module `github.com/moqasem061-dot/dawa24`)

## Rules for the executing model (read once)

- Read plan.md → "Executor guide" and research.md → R17 (do-not list) before T001.
- Windows: run `$env:GOTMPDIR='F:\gotmp'; $env:TMP='F:\gotmp'; $env:TEMP='F:\gotmp'`
  before any Go command (C: is full).
- After every task: `go build ./...` must pass. After every phase: run that phase's tests.
- Every user-facing string is `{ar,en}` in `internal/shared/i18n/catalog_supplierpay.go`.
- Money: `money.Amount` + `NUMERIC(14,2)` only. Never float.
- Never log or render credentials, tokens, Stryve bodies, or full mobile numbers.
- Do not commit unless the owner asks.

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: configuration, env and package skeletons

- [x] T001 Add Stryve and secrets config (STRYVE_ENABLED, STRYVE_BASE_URL https-only outside dev, STRYVE_PAY_HOSTS comma list defaulting to the base URL host, SECRETS_ENCRYPTION_KEYS, SECRETS_ENCRYPTION_KEYS_FILE, SECRETS_ACTIVE_KEY_ID; fail fast when STRYVE_ENABLED and keys/URL invalid; FILE and plain var are mutually exclusive) in internal/platform/config/stryve.go and register it in the config loader in internal/platform/config/config.go
- [x] T002 [P] Add config tests (valid, missing key, short key, duplicate key id, http URL in prod, both FILE and plain set, FILE unreadable) in internal/platform/config/stryve_test.go
- [x] T003 [P] Document the new variables with safe placeholders in .env.example and deploy/hostinger/.env.production.example (production uses SECRETS_ENCRYPTION_KEYS_FILE)
- [x] T004 [P] Mount the keys file as a docker secret (`/run/secrets/dawa24_secrets_keys`, read-only) for server and worker in deploy/hostinger/docker-compose.yml and docker-compose.yml
- [x] T005 [P] Create package docs and empty packages: internal/platform/secretbox/doc.go, internal/platform/stryve/doc.go, internal/platform/stryvegate/doc.go, internal/modules/supplierpay/doc.go, and docs/modules/supplierpay.md (entities, invariants, state machine copied from data-model.md)

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: crypto, schema, Stryve client, switches, permissions, module core. No story
can start before this phase is complete.

### Secretbox (research R2)

- [x] T006 [P] Write tests first: round trip; wrong AAD fails; tampered ciphertext fails; unknown key id fails; nonce uniqueness over 10k encryptions; key ring parse errors; re-encrypt to active key — in internal/platform/secretbox/secretbox_test.go
- [x] T007 Implement AES-256-GCM key ring (`New(keys map[string][]byte, active string)`, `Encrypt(plain, aad []byte) (keyID string, ct []byte, err)`, `Decrypt(keyID string, ct, aad []byte)`, `Reencrypt`), 12-byte random nonce prefixed to ciphertext, zeroing plaintext buffers where practical, in internal/platform/secretbox/secretbox.go
- [x] T008 Implement key loading from config (env or file, file mode warning if group/world readable, clear the env var after reading) in internal/platform/secretbox/load.go

### Database (data-model.md)

- [x] T009 Write migration 265: schema `supplierpay`; tables connections, credential_versions, invoices, invoice_events, refunds, buyer_numbers, lookup_attempts with all columns, CHECKs, indexes (partial unique `invoices(shipment_id) WHERE status <> 'cancelled'`; one `current` and one `pending` per connection; UNIQUE (connection_id, supplier_reference)), ENABLE+FORCE RLS with `platform.tenant_visible(...)` policies (invoices: supplier OR buyer; buyer_numbers and lookup_attempts: buyer only), grants to the app role, Arabic column comments — in db/migrations/265_supplierpay_schema.up.sql and its .down.sql
- [x] T010 [P] Write migration 266: `billing.platform_payment_methods` add `kind` (manual|integrated, default manual), `archived_at`, CHECK on provider_type; set wallet and cod to integrated; insert `stryve` row (integrated, provider_type 'stryve', is_checkout_enabled=false) — in db/migrations/266_payment_methods_kind.up.sql and .down.sql
- [x] T011 [P] Write migration 267: seed feature flag `stryve.enabled = false` (copy 262_erp_runtime_switch pattern) in db/migrations/267_stryve_feature_flag.up.sql and .down.sql
- [x] T012 Write isolation tests proving a cross-tenant read returns zero rows for every supplierpay table, including "supplier cannot read buyer_numbers" — in internal/modules/supplierpay/postgres/isolation_test.go

### Stryve client (contracts/stryve-outbound.md, research R3/R4)

- [x] T013 [P] Write signer tests with fixed vectors for `name=value,name=value` HMAC-SHA256 base64 in signed_field_names order, in internal/platform/stryve/signer_test.go
- [x] T014 [P] Implement the signer (single function `Sign(key []byte, fields []Field) string`; format isolated here only) in internal/platform/stryve/signer.go
- [x] T015 [P] Build a fake Stryve server (httptest) that verifies signatures, issues tokens, creates/checks/cancels invoices, check-number, send-for-signup, and can be told to return 500, timeouts, HTML, redirects, `success:false` with 200, oversized bodies — in internal/platform/stryve/fake/server.go
- [x] T016 Define the `Client` interface (Token, CreateInvoice, CheckStatus, CancelInvoice, CheckNumber, SignupLink) and typed request/response structs and our error codes (stryve_unavailable, credentials_rejected, signature_rejected, rate_limited, unexpected_response) in internal/platform/stryve/client.go
- [x] T017 Implement the HTTP client: base URL from config only, 10 s timeout, TLS ≥1.2, `CheckRedirect` returns error (no redirects), 64 KB body cap, JSON into fixed structs, `success != true` = failure, multipart/form encodings per call, Africa/Cairo `YmdHis` timestamps, logging only method/path/status/duration/our code — in internal/platform/stryve/http_client.go
- [x] T018 [P] Implement the two-layer limiter from research R4: global bucket across all connections (`STRYVE_GLOBAL_RPM`, default 60/min, 15 reserved for buyer calls, owner decision 2026-11-29) and per-connection bucket (45 background + 15 buyer); read `X-RateLimit-Remaining` (≤5 → pause all calls to the next minute) and 429/`Retry-After`; with a table test — in internal/platform/stryve/limiter.go and limiter_test.go
- [x] T019 [P] Implement per-connection circuit breaker (copy internal/platform/gateway/breaker.go behaviour) in internal/platform/stryve/breaker.go
- [x] T020 Write client contract tests against the fake for all six calls and every failure mode (no redirect followed, cap enforced, success:false, 401 refresh once) in internal/platform/stryve/http_client_test.go

### Switches and permissions (research R13)

- [x] T021 [P] Implement stryvegate (deployment switch from config AND runtime flag `stryve.enabled`; `Enabled(ctx)`, `RequireEnabled` → 404), copying internal/platform/erpgate/erpgate.go, in internal/platform/stryvegate/stryvegate.go with tests in stryvegate_test.go
- [x] T022 [P] Add `stryve.enabled` to defaultCoreFlags in internal/platform/features/features.go
- [x] T023 [P] Register permissions `vendor.payment_integration.manage` (owner/admin roles by default) in internal/platform/rbac/catalog_vendor.go and `platform.payment.stryve.manage` in the admin catalog file under internal/platform/rbac/

### Module core

- [x] T024 Write domain tests (all allowed/forbidden invoice transitions; check schedule: +5 min ≤1 h, +1 h ≤48 h, +24 h ≤90 d, then nil; reference format `D24-<shipment>-<8 base32>`; Egyptian mobile normalisation `^01[0125][0-9]{8}$`; order payment-status derivation) in internal/modules/supplierpay/domain_test.go
- [x] T025 Implement domain types, statuses, transitions, schedule, reference generator (crypto/rand), mobile normaliser, payment-status derivation in internal/modules/supplierpay/domain.go
- [x] T026 Define ports (ShipmentReader, StepUpVerifier, Notifier, Mailer, Auditor, Clock, StryveClientFactory, Secretbox) in internal/modules/supplierpay/ports.go and repository interfaces in internal/modules/supplierpay/repository.go
- [x] T027 Implement repository base (tenant reads/writes via db.InTx/InReadTx with explicit org filters; supplier-side invoice queries use an explicit column list without redirect_url/return_token_hash) in internal/modules/supplierpay/postgres/repository.go
- [x] T028 [P] Implement job/admin repositories (the only places using database.AsSystem, each call with a justification comment) in internal/modules/supplierpay/postgres/jobs_repo.go and internal/modules/supplierpay/postgres/admin_repo.go
- [x] T029 [P] Add `VerifyPassword(ctx, userID, password) error` (constant-time, same hashing as login, counts toward lockout) in internal/modules/identity/service_password.go with tests in internal/modules/identity/service_password_test.go
- [x] T030 [P] Register notification events supplierpay.payment_opened, paid, invoice_cancelled, refund_due, refunded, connection_changed, connection_failing, refund_disputed with ar/en templates (no Stryve links in bodies) in internal/modules/notifications/registry_supplierpay.go
- [x] T031 [P] Add all bilingual strings (flash, errors, statuses, notices, emails) in internal/shared/i18n/catalog_supplierpay.go (US1 strings and all error keys are in; later stories append theirs)
- [x] T032 Add request-log redaction for paths starting `/payments/stryve/return/` in the request logging middleware under internal/platform/httpx/ (and a test asserting the token never appears in log output)
- [x] T033 Wire module construction (secretbox, client factory, ports, gate) in cmd/server/supplierpay_wiring.go and call it from the composition root; register an empty worker set in cmd/worker/supplierpay.go (built as internal/composition/supplierpayports + cmd/server/supplierpay_wiring.go + cmd/worker/supplierpay.go; the worker registers the US1 jobs)

**Checkpoint**: `go build ./...` and all Phase 2 tests pass. Stories can start.

---

## Phase 3: User Story 1 — Supplier connects its Stryve account (P1) 🎯 MVP

**Goal**: a supplier securely connects, replaces (with 24 h hold), switches off and
disconnects its Stryve account; nothing secret ever leaks.

**Independent test**: connect against the fake/test Stryve, see masked status, replace →
pending 24 h with alerts, cancel, disconnect; canary secrets never appear anywhere.

### Tests for User Story 1 (write first)

- [x] T034 [P] [US1] Service tests: connect requires step-up (password, TOTP when MFA on, lockout after 5 failures/15 min); probe fail-closed table from research R3 (403 Invalid signature, not-found pass, success:true, 500, timeout, HTML); first connect active now; replace pending with effective_at +24 h; cancel pending; promote at effective time; disconnect refused with open invoices; alerts to all managers; every action (connect, replace, cancel pending, promote, toggle, disconnect, failed step-up) writes one audit row with actor, org, action and outcome and no secret or ciphertext in it (SEC-T03) — in internal/modules/supplierpay/connection_service_test.go
- [x] T035 [P] [US1] Handler tests: permission required; CSRF required; forms never re-render values; flash messages bilingual; rate limit 5/10 min/org — in internal/ui/vendor_stryve_settings_test.go
- [x] T036 [P] [US1] Canary leak test helper: connect with known canary client ID/secret/signing key, then scan page HTML, JSON APIs, audit rows, notification rows, emails sent by the mock mailer and captured slog output for any canary substring — in internal/ui/stryve_canary_test.go (extend it in later stories)

### Implementation for User Story 1

- [x] T037 [US1] Implement credential storage (encrypt each field with AAD `supplierpay.connection:<org>:<column>:<version>`, write `credential_versions`, `client_id_hint` = last 4) in internal/modules/supplierpay/postgres/credentials.go (sealing is in internal/modules/supplierpay/credentials.go; postgres/credentials.go stores and loads ciphertext only)
- [x] T038 [US1] Implement the connection probe (token, then signed check-status for a random reference; outcomes per research R3) in internal/modules/supplierpay/probe.go
- [x] T039 [US1] Implement ConnectionService: Connect, Replace (pending), CancelPending, Promote, Toggle, Disconnect (with cancel_unpaid option), status read model without secrets; step-up via StepUpVerifier; audit every action; notify all managers in-app and by email — in internal/modules/supplierpay/connection_service.go
- [x] T040 [US1] Implement the promote-pending periodic job (every minute, promotes due pending versions, alerts) in internal/modules/supplierpay/jobs/promote_pending.go and register it in cmd/worker/supplierpay.go
- [x] T041 [US1] Implement the purge-retired-credentials job (delete retired versions not used by any non-final invoice; destroy all on completed disconnect) in internal/modules/supplierpay/jobs/purge_credentials.go and register it in cmd/worker/supplierpay.go
- [x] T042 [US1] Build the settings page (status card, masked ID, pending change banner with cancel, write-only form with autocomplete="off", password and TOTP fields, toggle, disconnect with confirmation) in internal/ui/pages/vendor_stryve_settings.templ and run templ generate
- [x] T043 [US1] Add handlers and routes (GET/POST settings, pending/cancel, toggle, disconnect) behind stryvegate, CSRF and `vendor.payment_integration.manage` in internal/ui/vendor_stryve_handlers.go and internal/ui/vendor_routes_stryve.go; add the settings link to the vendor nav
- [x] T044 [US1] Show the supplier its admin suspension reason (read-only) on the settings page in internal/ui/pages/vendor_stryve_settings.templ
- [x] T045 [US1] Security checkpoint (SEC-T02): run `/speckit-security-review-staged` on the US1 changes (credential storage, probe, step-up, settings page); fix every High/Critical finding before Phase 4; save the report under docs/security/security-reviews/ (done by hand: docs/security/security-reviews/2026-11-29-stryve-us1-staged.md, no High/Critical open)

**Checkpoint**: US1 works alone; T034–T036 pass; T045 has no open High/Critical finding.

---

## Phase 4: User Story 2 — Buyer chooses Stryve and pays each accepted shipment (P1)

**Goal**: checkout offers Stryve when every supplier supports it; acceptance creates one
invoice; buyer pays on Stryve; paid only from Stryve's answer.

**Independent test**: one connected supplier and a Stryve test buyer: order with Stryve,
accept, pay, see Paid on both sides.

### Tests for User Story 2 (write first)

- [x] T046 [P] [US2] Concurrency test: accept the same shipment via website path and ERP path in parallel → exactly one non-cancelled invoice and one create job, in internal/modules/supplierpay/postgres/accept_concurrency_test.go and cmd/server/supplierpay_accept_test.go (real website/ERP race, negotiation accept, transaction rollback, encrypted job token, deferred reconnect)
- [x] T047 [P] [US2] Stryve-down test: fake returns 5xx/timeouts → shipment acceptance succeeds, invoice stays preparing, retries scheduled; checkout with cod/wallet unaffected; quota abuse (SEC-T04): 20 rapid manual checks on one invoice by buyer, supplier and admin → at most one Stryve call per 60 s for that invoice, and background jobs never use the 15/min buyer reserve of the 60/min limit; paid transition (SEC-T03) writes invoice_events and an audit row — in internal/modules/supplierpay/invoice_service_test.go
- [x] T048 [P] [US2] Money exactness test (0.10, 1234.55, 99999.99 from shipment total to request body string) and reference adoption test (adopt only after recorded timeout with exact reference; otherwise alert) in internal/modules/supplierpay/invoice_amount_test.go
- [x] T049 [P] [US2] Forged return test: random, foreign-buyer and replayed tokens → no state change, identical neutral response; paid only after check-status paid for our invoice ID — in internal/ui/stryve_return_test.go
- [x] T050 [P] [US2] Redirect host test: stored redirect_url with other host, http, userinfo, `//host`, fragment → refused; valid URL rendered only via data-href — in internal/ui/stryve_go_test.go
- [x] T051 [P] [US2] Checkout rule test: Stryve offered/accepted only when platform on and every supplier active and unsuspended; reason shown per supplier; server rejects forged `payment_method=stryve` — in internal/ui/customer_checkout_stryve_test.go
- [x] T052 [P] [US2] Access matrix test (SEC-T01): every Stryve route (pay, go, return, number, check, vendor settings and actions, admin) × {owning org user, other buyer org, other supplier org, user without the permission, admin, anonymous} → 404/403 and no state change except for the allowed actor; every POST without a CSRF token → 403; supplier-side responses never contain `redirect_url` or return tokens — in internal/ui/stryve_access_matrix_test.go (extend it in US4, US5 and US6)

### Implementation for User Story 2

- [x] T053 [US2] Implement `OnShipmentAccepted(ctx, tx, shipment)` (insert preparing invoice with amount = shipment total_amount, random supplier_reference, hashed return token, connection + current credentials_version; ON CONFLICT DO NOTHING; enqueue unique create job in the same tx) in internal/modules/supplierpay/invoice_service.go. Connection changed after checkout (SEC-T05): supplier switched Stryve off or admin-suspended → still create the invoice with the current credentials (the buyer already chose Stryve; "off" only blocks new checkouts); disconnected (no current credentials) → do not create, mark the invoice `needs_connection`, warn the supplier on the accept screen to reconnect, and offer the buyer to switch that shipment to another enabled method; the invoice is created when the supplier reconnects. Cover these three cases in T046's file
- [x] T054 [US2] Register the accept hook for every accept path: website/ERP/admin via the transactional acceptance hook in cmd/server/supplierpay_accept.go (registered on API and UI repositories), and add hook support to negotiation accept in internal/modules/commerce/postgres/negotiation_accept.go (invoice work only when the order's payment_method is `stryve`; integration coverage in cmd/server/supplierpay_accept_test.go)
- [x] T055 [US2] Implement the create-invoice worker (decrypt credentials for the invoice's version, check-status by reference first when create_timed_out_at is set, create, store invoice ID + validated redirect_url, move to awaiting_payment, schedule first check, notify buyer payment_opened; backoff 1/5/15/60 min then hourly; alert after 5 failures; `signature_rejected` on create marks the connection "needs attention" and alerts supplier + admin at once (research R18: the probe does not sign `amount`)) in internal/modules/supplierpay/jobs/create_invoice.go and register it in cmd/worker/supplierpay.go
- [x] T056 [US2] Implement Check (cooldown 60 s per invoice for manual triggers; paid only on success==true, matching invoice ID, status paid; write invoice_events, audit, notify buyer+supplier) and the periodic recheck job using FOR UPDATE SKIP LOCKED and the limiter in internal/modules/supplierpay/invoice_check.go and internal/modules/supplierpay/jobs/recheck.go
- [x] T057 [US2] Implement order payment_status derivation for Stryve orders (paid / partially_paid / partially_refunded / refunded) via a commerce port, in internal/modules/supplierpay/invoice_service.go and cmd/server/supplierpay_wiring.go
- [x] T058 [US2] Checkout: offer `stryve` only under the rule; explain per supplier; one-line lookup notice; server-side enforcement in internal/ui/customer_checkout_core.go, cmd/server/api_checkout_buyer.go and internal/ui/pages/customer_checkout.templ
- [x] T059 [US2] Pay flow: POST pay (permission, ownership, state; 303 to number page if US3 needs input, else to go), GET go (re-validate URL, data-href + nonce'd script, no-referrer, no-store) in internal/ui/customer_stryve_pay_handlers.go, internal/ui/pages/customer_stryve_go.templ and internal/ui/customer_routes_stryve.go
- [x] T060 [US2] Return handler GET /payments/stryve/return/{token} (hash lookup, trigger check, 303 to order page, neutral page for unknown) in internal/ui/customer_stryve_return_handler.go
- [x] T061 [US2] Show per-shipment Stryve status, amount, Pay and Check buttons on the buyer order page in internal/ui/pages/customer_order_detail.templ (and the shipment component it uses)
- [x] T062 [US2] Extend the canary leak test to the checkout, pay, go and order pages in internal/ui/stryve_canary_test.go
- [x] T063 [US2] Security checkpoint (SEC-T02): run `/speckit-security-review-staged` on the US2 changes (accept hook, workers, pay/go/return, checkout); fix every High/Critical finding before starting US3–US7; save the report under docs/security/security-reviews/

**Checkpoint**: US1 + US2 give a working MVP payment flow; T052 passes; T063 has no open High/Critical finding.

---

## Phase 5: User Story 3 — Buyer without a known Stryve account (P1)

**Goal**: find the buyer's Stryve number at pay time without leaking it.

**Independent test**: three cases (branch registered; only user registered; neither) and
the sign-up path.

### Tests for User Story 3 (write first)

- [x] T064 [P] [US3] Lookup order and rate-limit tests (remembered → branch → user → ask; 10 auto lookups/branch/hour; 3 typed/10 min; invalid format never sent) in internal/modules/supplierpay/buyer_number_service_test.go
- [x] T065 [P] [US3] Privacy test: no lookup before Pay is pressed; supplier pages, supplier queries, exports and ERP reads never contain the buyer number; logs only last 3 digits — in internal/ui/stryve_buyer_number_privacy_test.go

### Implementation for User Story 3

- [x] T066 [US3] Implement BuyerNumberService (resolve, confirm typed number, remember per branch, change number, lookup_attempts logging with suffix only, sign-up link with host validation) in internal/modules/supplierpay/buyer_number_service.go
- [x] T067 [US3] Gate the Pay flow on the resolved number (research R10): confirmed Stryve user → continue to /go; not a user → number page with sign-up. The number is never sent in the create call and never stored on the invoice; add a test that the create request has no `mobile_number` field — in internal/modules/supplierpay/invoice_service.go and invoice_service_test.go
- [x] T068 [US3] Number page GET/POST /customer/payments/stryve/number (empty field when unknown, sign-up link when not a Stryve user, return to pay) in internal/ui/customer_stryve_number_handlers.go and internal/ui/pages/customer_stryve_number.templ
- [x] T069 [US3] Let buyers change the remembered number from their payment settings page in internal/ui/pages/ (existing customer payment settings template) and internal/ui/customer_stryve_number_handlers.go

---

## Phase 6: User Story 4 — Supplier sees which shipments are paid (P2)

**Goal**: payment status on supplier pages and in the ERP API.

**Independent test**: pay a shipment, check supplier order page and ERP sales read.

### Tests for User Story 4 (write first)

- [x] T070 [P] [US4] ERP contract test: `payment` appended last, null for non-Stryve, statuses/amount/refund shape per contracts/erp-api.md, no mobile number; status change makes the order appear under state=changed — in internal/modules/erp/http/order_shape_payment_test.go

### Implementation for User Story 4

- [x] T071 [US4] Show Stryve status, paid date and invoice reference on supplier order and shipment pages in internal/ui/pages/vendor_order_detail.templ (and the vendor order list badge)
- [x] T072 [US4] Add a payment-status reader port for erp and append `payment` to feed orders in internal/modules/erp/ports.go, internal/modules/erp/http/order_shape.go and the adapter in cmd/server/supplierpay_wiring.go
- [x] T073 [US4] Bump the order's changed marker on every invoice status change (via a port into erp's changed-tracking) in internal/modules/supplierpay/invoice_service.go and cmd/server/supplierpay_wiring.go
- [x] T074 [US4] Supplier "Check now" button (cooldown) POST /vendor/orders/{shipment}/stryve/check in internal/ui/vendor_stryve_order_handlers.go and internal/ui/vendor_routes_stryve.go; add the route to internal/ui/stryve_access_matrix_test.go

---

## Phase 7: User Story 5 — Changes after the invoice exists (P2)

**Goal**: cancel unpaid invoices; refund-due for paid ones.

**Independent test**: cancel an accepted unpaid shipment; cancel/return a paid one.

### Tests for User Story 5 (write first)

- [x] T075 [P] [US5] Tests: cancel/reject/fail with unpaid invoice → Stryve cancel then status cancelled; cancel failure → retried, not shown cancelled; cancel answer with `success:true` but follow-up still `pending` → not cancelled, retried; undocumented cancel body → not cancelled; paid-during-cancel → paid then refund_due; paid then cancelled/returned → refund_due with amount; supplier marks refunded; buyer reports not received → disputed + admin alert; every cancelled, refund_due, refunded and disputed transition writes invoice_events and an audit row (SEC-T03) — in internal/modules/supplierpay/refund_service_test.go

### Implementation for User Story 5

- [x] T076 [US5] Hook cancel/reject/fail/return transitions (all paths, including buyer cancel and API cancel) to supplierpay via ShipmentTxHook in cmd/server/supplierpay_wiring.go; enqueue a cancel job instead of calling Stryve in the tx
- [x] T077 [US5] Implement the cancel-invoice job per contracts/stryve-outbound.md "Cancel": set `cancel_requested_at` and hide Pay at once; call cancel; mark `cancelled` only when the answer has `success == true` and a follow-up check-status is no longer `pending`; `paid` answer → paid then refund_due; otherwise retry 1/5/15/60 min, increment `cancel_attempts`, admin alert after 5 — in internal/modules/supplierpay/jobs/cancel_invoice.go
- [x] T078 [US5] Implement RefundService (due, mark refunded with ≤100-char reference, disputed) with audit and notifications in internal/modules/supplierpay/refund_service.go
- [x] T079 [US5] Supplier "Mark refunded" and buyer "Refund not received" actions and display in internal/ui/vendor_stryve_order_handlers.go, internal/ui/customer_stryve_pay_handlers.go and the order templates; add both routes to internal/ui/stryve_access_matrix_test.go

---

## Phase 8: User Story 6 — Admin controls and oversight (P2)

**Goal**: platform switch, per-supplier suspension, full visibility without secrets.

**Independent test**: toggle the switch, suspend a supplier, find an invoice by order number.

### Tests for User Story 6 (write first)

- [x] T080 [P] [US6] Tests: switch off hides checkout and stops new invoices but open invoices keep being checked/payable; suspend/unsuspend with reason; pending changes listed; every admin action audited; canary secrets absent from admin pages — in internal/ui/admin_stryve_test.go

### Implementation for User Story 6

- [x] T081 [US6] Admin service methods (switch via features.Set, suspend/unsuspend, list connections without secrets, list invoices with filters, refunds, failures, recent connection changes, re-check) in internal/modules/supplierpay/admin_service.go using postgres/admin_repo.go
- [x] T082 [US6] Admin page and routes behind `platform.payment.stryve.manage` + CSRF in internal/ui/pages/admin_stryve.templ, internal/ui/admin_stryve_handlers.go and internal/ui/admin_routes_stryve.go; add it to the admin nav; add every admin route to internal/ui/stryve_access_matrix_test.go

---

## Phase 9: User Story 7 — A cleaner payment methods section (P3)

**Goal**: grouped Manual/Integrated methods, audit, archive, consistent checkout.

**Independent test**: grouped page; edit appears in audit; deleting a used method archives it.

### Tests for User Story 7 (write first)

- [x] T083 [P] [US7] Tests: audit before/after on create/edit/toggle/delete; used method archived not deleted; provider_type validated server-side; checkout list equals server-accepted list incl. wallet; prepaid wording only when actually settled — in internal/modules/billing/payment_methods_service_test.go and internal/ui/admin_payment_methods_test.go

### Implementation for User Story 7

- [x] T084 [US7] Add kind/archive/validation/audit to the service and repo in internal/modules/billing/payment_methods_service.go and internal/modules/billing/postgres/platform_methods.go; integrated rows cannot be deleted or given account fields
- [x] T085 [US7] Group the admin page into Manual and Integrated with clear checkout/deposit switches and bilingual messages (fix the hard-coded Arabic toggle message) in internal/ui/pages/admin_settings_payment.templ and internal/ui/admin_payment_methods_handlers.go
- [x] T086 [US7] Make checkout render and accept the same list (wallet only when its row is checkout-enabled) in internal/ui/customer_checkout_core.go and internal/ui/pages/customer_checkout.templ
- [x] T087 [US7] Replace `IsPrepaidPaymentMethod` with settled-state logic (Stryve unpaid is not settled) and add the `stryve` name in `FormatPaymentMethodName` in internal/ui/pages/order_payment_helpers.go
- [x] T088 [P] [US7] Update assistant dataset enums (payment methods incl. stryve, instapay, bank_transfer, card, vodafone_cash; full payment_status list) in internal/modules/assistant/datasets/catalog.go

---

## Phase 10: User Story 8 — Instant payment confirmation from Stryve (P2)

**Goal**: signed return values and the optional Stryve callback trigger an immediate check;
they never mark paid by themselves (research R19, contracts/stryve-inbound.md).

**Independent test**: supplier sets the callback; buyer pays and closes the tab; "Paid"
within a minute; forged callbacks change nothing.

### Tests for User Story 8 (write first)

- [x] T089 [P] [US8] Signal verification tests: data rebuilt from received `signed_field_names` in order; official vector format; field list missing `amount`, `paid`, `supplier_reference`, `transaction_time` or both id names → rejected; `stryve_reference` and `stryve_invoice_id` both accepted; previous key accepted only within 24 h of a replace; URL-encoded field list decoded once — in internal/platform/stryve/signal_test.go
- [x] T090 [P] [US8] Webhook tests for every row of contracts/stryve-inbound.md §2 (unknown token, bad signature, weak fields, foreign reference, amount mismatch, valid, rate limit, 64 KB); 20 identical callbacks → one Stryve check per minute; no session cookie set; CSRF exemption applies only to `/webhooks/stryve/`; raw body, signature and query never in logs or DB — in internal/ui/stryve_webhook_test.go
- [x] T091 [P] [US8] Return-signal and amount-review tests: valid signed return → immediate check; invalid → normal check plus bad_signal receipt; amount mismatch → admin alert, `amount_review` set, check-status `paid` does not set paid until an admin clears it (audited) — in internal/ui/stryve_return_signal_test.go and internal/modules/supplierpay/signal_service_test.go

### Implementation for User Story 8

- [x] T092 [US8] Migration 268_supplierpay_signals (data-model "Added by migration 268": callback token columns, `amount_review`, `last_signal_at`, `callback_receipts` with RLS) plus its cross-tenant isolation test — in db/migrations/268_supplierpay_signals.up.sql, .down.sql and the existing isolation test file used by T012
- [x] T093 [US8] Implement `VerifySignal(keys, values)` per contracts/stryve-inbound.md (constant-time compare, required field set) in internal/platform/stryve/signal.go
- [x] T094 [US8] Implement SignalService (resolve callback token by hash with AsSystem in webhook_repo.go only, then org-scoped; write callback_receipts without raw data; amount check; enqueue check with 60 s cooldown) and make Check refuse paid while `amount_review` is true — in internal/modules/supplierpay/signal_service.go, internal/modules/supplierpay/postgres/webhook_repo.go and internal/modules/supplierpay/invoice_check.go
- [x] T095 [US8] Webhook route POST /webhooks/stryve/{callback_token}: mounted outside session and CSRF by exact prefix, rate limits 120/min per token and 300/min per IP, 64 KB cap, form or JSON, neutral answers; path redacted in the request logger — in internal/ui/stryve_webhook_handler.go, the router file that mounts public routes, and internal/platform/httpx/ (logger)
- [x] T096 [US8] Extend the return handler (T060) to verify Stryve's signed query values via SignalService, set `Referrer-Policy: no-referrer`, and drop the query string from request logs for `/payments/stryve/return/` — in internal/ui/customer_stryve_return_handler.go and internal/platform/httpx/
- [x] T097 [US8] Supplier callback settings: create/replace (step-up) and remove; show the full URL once via POST → 303 → GET one-time flash with `Cache-Control: no-store`; bilingual help text; alert all managers (`supplierpay.callback_changed`) — in internal/ui/vendor_stryve_handlers.go, internal/ui/vendor_routes_stryve.go and internal/ui/pages/vendor_stryve_settings.templ (run templ generate)
- [x] T098 [US8] Admin: list recent failed/suspicious signals per supplier and the amount-review clear action (reason required, audited) — in internal/ui/admin_stryve_handlers.go, internal/ui/admin_routes_stryve.go and internal/ui/pages/admin_stryve.templ
- [x] T099 [US8] Register notifications `supplierpay.amount_mismatch` (admin) and `supplierpay.callback_changed` (managers, in-app + email) with ar/en templates; add the new vendor/admin routes to internal/ui/stryve_access_matrix_test.go and the callback URL plus a signal signature to the canary list in internal/ui/stryve_canary_test.go — in internal/modules/notifications/registry_supplierpay.go

**Checkpoint**: T089–T091 pass; a forged or unsigned signal never changes an invoice.

---

## Phase 11: Polish & Cross-Cutting Concerns

- [x] T100 [P] Add `payment` to OpenAPI (internal/modules/erp/http/spec/openapi.yaml), the docs page (docs/erp-api/index.html), and regenerate Postman with docs/erp-api/oas2postman.py; run go test ./internal/modules/erp/... ./cmd/cli/
- [x] T101 [P] Add `dawa24-cli secrets rotate` (re-encrypt all credential_versions to the active key, dry-run flag, audit) in cmd/cli/secrets_rotate.go with a test
- [x] T102 [P] Update docs/modules/billing.md, docs/modules/commerce.md, docs/modules/supplierpay.md and docs/security/SECURITY_DATABASE_AND_SECRETS.md (new env vars, key file, rotation, threat notes)
- [x] T103 Run the full canary leak test across every Stryve surface (vendor, buyer, admin, ERP, notifications, emails, audit, logs) in internal/ui/stryve_canary_test.go
- [ ] T104 Browser check: open every Stryve page (vendor settings, checkout, pay/go, number, order pages, admin) in the browser pane with the dev server; confirm zero CSP violations in the console and no layout overflow at 375 px; record results in specs/003-stryve-supplier-payments/quickstart.md under a "Results" heading
- [x] T105 Run the verification block from plan.md ("Executor guide" → 3) and fix anything red
- [ ] T106 Run the manual E2E in quickstart.md against Stryve's test environment; pin the observed probe "not found" answer, the cancel answer and a real return/callback signature (field names as Stryve actually sends them) in internal/platform/stryve/http_client_test.go and signal_test.go
- [x] T107 Run `/speckit-security-review-branch` and resolve any High/Critical finding

---

## Dependencies & Execution Order

### Phase dependencies

- Setup (T001–T005) → Foundational (T006–T033) → user stories.
- US1 (connection) is required by US2 (an invoice needs a connection).
- US3 depends on US2's pay flow (T059).
- US4, US5, US6 depend on US2 (invoices exist). They are independent of each other.
- US7 is independent of US1–US6 except T086/T087 touch checkout code also touched by T058 —
  do T058 first.
- US8 depends on US2 (return handler T060, Check T056) and, for T098, US6's admin page.
- Polish runs last; T100 needs T072.

### Within each story

Tests first (they must fail) → storage/service → jobs → handlers/templates → checkpoint.

### Parallel opportunities

- Phase 1: T002–T005 together after T001.
- Phase 2: T006, T010, T011, T013, T014, T015, T018, T019, T021, T022, T023, T029, T030,
  T031 in parallel; T007 after T006; T016→T017→T020; T024→T025→T026→T027/T028.
- After US2: US4, US5, US6 in parallel (different files), and US7 once T058 is done.

## Parallel Example: User Story 2

```text
Together: T046 (concurrency test), T047 (Stryve-down test), T048 (money/reference test),
          T049 (forged return test), T050 (redirect host test), T051 (checkout rule test),
          T052 (access matrix test)
Then:     T053 → T054 → T055 → T056 → T057; T058, T059, T060, T061 after T053
```

## Implementation Strategy

### MVP first

1. Phases 1–2 (foundation).
2. US1 (connect) + US2 (pay) → validate the full payment flow on Stryve's test
   environment. This is the smallest shippable slice; keep `stryve.enabled` off in
   production until the go-live checklist in quickstart.md is done.

### Incremental delivery

3. US3 (automatic number) → US4 (supplier + ERP visibility) → US5 (cancel/refund) → US6
   (admin) → US7 (payment methods cleanup) → US8 (instant confirmation) → Polish.

## Notes

- 107 tasks (three added by the tasks security review, docs/security/security-reviews/2026-11-29-stryve-tasks.md; eleven for User Story 8 after Stryve's PDF guide). Every task names its file(s). [P] = different files, no unfinished dependency.
- If a file path in a task does not exist under that exact name (for example an order
  detail template), find the existing equivalent and note the real path in the task.
- Stop and report instead of guessing when the code contradicts plan.md or research.md.

### US2 execution evidence (2026-11-29)

- T047–T051: real Postgres create/check tests and client fake HTTP tests cover provider failure, exact amounts, strict optional-field adoption, shared 60-second cooldown, paid history/audit, forged returns and redirects. API/UI eligibility tests preserve cod/wallet choices.
- T052: currently mounted pay/go/check/method/return and supplier settings routes covered; extend for US3–US8 as required by those tasks.
- T053: owner authorized all enabled per-shipment alternatives. Migration269, transaction ports, buyer picker, supplier warning, wallet debit/refund and manual/COD settlement implemented. `TestStryveWebsiteAndERPConcurrentAcceptance/per_shipment_alternatives` proves one concurrent wallet debit, exact refund, partial/full manual receipts, cash collection and unchanged other shipments. Tests also reject forged/foreign methods and ignore submitted buyer/wallet IDs.
- T055–T062: create/recheck workers, order aggregation, checkout gates, private validated hop, one-use owned return, per-shipment buyer view and expanded real credential canary implemented. US3 adds the number gate to the initial pay/go flow.

### US3 / independent US4 evidence (2026-11-29)

- T064–T069 complete: resolution order, normalized-only provider calls, branch-locked quotas (10 auto/hour; 3 typed/10min), buyer-only storage, explicit Pay gating, confirmed-only go route, safe signup URLs, and saved-number change from wallet payment settings. Changes do not look up numbers until Pay. Real fake-HTTP + Postgres and UI/access/CSRF/canary tests pass.
- T071/T074 complete: supplier list badge/detail status, exact amount, paid date/reference and own-supplier Check action; safe SQL projection has no buyer number/link/token. Supplier route matrix and full supplier page credential canary pass.
- T073 complete: migration270 adds an ERP payment-change marker; all implemented invoice transitions update it through composition. The real sales/purchase `state=changed` read returns acknowledged orders after payment changes; reacknowledgement clears that state.
- T070/T072 waiting for owner input: purchase feed rows aggregate multiple supplier shipments, while the planned singular payment object has one invoiceRef/amount. Asked whether to retain `payment` with an aggregate and shipment entries or append a `payments` array. No guessed response shape has been implemented. Remaining US5–US8/polish tasks stay unchecked.

### ERP owner decision applied (2026-11-29)

T070/T072 complete: owner selected `payment` with aggregate status/amount and individual `shipments` entries on purchase orders. Sales retain one payment. Batch payment reader scopes rows to the ERP principal; real Postgres tests prove exact1235.55 across two invoices and zero rows for another buyer. Order shape/null-last/exact-string/refund tests pass, existing ERP HTTP contracts are updated, OpenAPI/docs/Postman regenerated, and their tests pass. No unresolved ERP shape question remains.

### US5 execution evidence (2026-11-29)

T075–T079 complete: cancellation worker/backoff, transactional hooks across shipment/order/API/negotiation/disconnect, immediate Pay block, strict success+follow-up cancellation confirmation, paid-during-cancel→paid→refund_due, exact refunds, supplier record/buyer dispute UI/actions, audit/history and route/CSRF matrix. Real Postgres tests cover failures/undocumented answers/pending-after-success, exact due amount, idempotency, foreign ownership, reference limit, an in-flight create completing late, and durable disconnect cancellation. Root API hook test forces rollback after enqueue and proves no flag/job escapes. Full supplierpay suite and focused UI tests pass. Uncertain attempted creates with no discoverable remote ID fail closed and retry/alert rather than be marked cancelled with a possible orphan upstream invoice.

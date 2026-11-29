## Final run (2026-11-29)

105 of 107 tasks done. T090, T099-T103, T105, T107 were verified/completed this run (most code already existed; tests pass, docs/supplierpay.md refreshed, branch security review written: no Critical/High). **T104 (browser check) is not done** - no browser run was made; **T106 is blocked** on Stryve test credentials. Details and pre-existing unrelated failures: quickstart.md "Results - final run" and tmp/plan/implement_final_report.md. Keep the runtime flag off until T104/T106 and the go-live checklist are finished.

## Aligned with Stryve's supplier-integration docs — 2026-11-29 (latest)

Stryve published `https://portal-staging.getstryve.app/docs/supplier-integration`; it
supersedes the Bruno export and PDF. Fixed to match it (see contracts/stryve-outbound.md
header): `STRYVE_BASE_URL` must end in `/api/v1`; JSON request bodies; UTC timestamps;
exact signed-field lists (callback signs 4 fields with no invoice id, return signs 5 with
`stryve_invoice_id`); signal amounts parsed as EGP decimals (previously read as piastres,
which flagged every valid signal); all documented invoice statuses handled without the
one-minute retry; check-status `amount` verified; create retry reuses the existing
invoice by `supplier_reference`; signup "already registered" handled. Stryve, supplierpay,
ERP, CLI/worker and gate suites pass. Still open: T104 browser CSP check, T106 E2E against
Stryve staging, rate-limit scope and production URL from Stryve.

## Continuation update — US6/US7 complete, US8 started

Admin Stryve oversight and payment-method administration are implemented and verified. T080–T088 are complete. Admin operations audit switch/suspension/check requests; the safe overview includes filters, pending replacements, refunds and failures. Payment methods now validate providers, audit before/after, archive used rows, protect integrated methods, and render separate Manual/Integrated groups with bilingual controls. Checkout renders and accepts the same available rows, including wallet/COD. Delivery or electronic method alone no longer implies payment settled. Assistant payment enums include all states.

Verification: real restricted-role Postgres admin lifecycle and payment-method lifecycle tests passed; UI Stryve/access/CSRF/canary and relevant page/checkout/payment tests passed; module-boundary/CSP/isolation gate selection passed. Platform signature tests now cover field order, required fields, both ID aliases, tampering, one decode and expired previous keys. Signal service/migration/routes still being built. No commit/push/branch switch. Keep runtime flag off.

# HANDOFF — Feature 003 "Pay Suppliers With Stryve" (for the next AI agent)

Written 2026-11-29 after implementation run 1. Read this file first, then follow
"Reading order". Everything here is current as of that date; verify before trusting.

## US5 now complete — latest continuation

T075–T079 are implemented and checked. Invoice cancellation and refunds, all commerce/disconnect hooks, cancel worker registration (worker count5), supplier Mark refunded and buyer Refund not received now exist. Full supplierpay Postgres suite and focused UI tests pass. Cancellation never calls Stryve inside the commerce transaction; Pay blocks immediately. An ambiguous/in-flight create is not locally cancelled until reconciled, to avoid orphaning an upstream invoice. Refund disputes remain flagged for admin review; supplier actions do not erase a dispute. Next: **US6 T080–T082**, then US7/US8/polish. The older "US5 has not started" note is superseded.

## ERP decision resolved — latest state

Owner selected `payment` with aggregate status/amount plus a `shipments` array of individual payments on purchase orders. Implemented in the batch ERP payment-reader port, composition adapter, safe supplierpay projection and final feed field. Sales remain single-shipment. T070/T072 are complete; **US2, US3 and US4 are now complete**. Canonical/embedded OpenAPI, documentation and Postman generation/tests updated. No pending question remains. Next: **US5 T075–T079**, then US6–US8 and polish. Cancellation/refund implementation has not started yet. The prior "waiting" wording below is historical and superseded.

## Latest continuation — Codex, 2026-11-29 (supersedes older updates)

- **US2 T046–T063 and US3 T064–T069 are complete.** Also T071/T073/T074 (independent US4 supplier views/check and ERP change tracking). Tasks and quickstart have evidence. Full feature remains incomplete and runtime activation is not authorized by these checks.
- Owner approved all enabled **per-shipment alternatives** for disconnected invoices. Migration269 adds override/manual settlement fields and permits cancelling a credentials-less local invoice. The parent keeps stryve; wallet alternatives use existing exact debit/refund ledger, manual receipts and COD collection feed the combined order aggregate. Real race tests prove one debit, exact refund and unchanged other shipments.
- Owner approved optional `supplier_reference`/`redirect_url` fields with **fail-closed adoption** if either is absent. Client/worker/tests implement this. Prior decisions remain60/minute with15 buyer reserve and encrypted return token in job args.
- Buyer surfaces include private validated hop, one-use owned returns, checkout eligibility, status/actions and number gate. Numbers resolve only after Pay, remembered→branch→ordering user, with DB quotas10 auto/hour and3 typed/10min. Settings change clears confirmation without provider calls. Supplier safe projections/Check and real full-page canary are covered.
- **Required unanswered owner question (T070/T072):** ERP purchase rows aggregate multiple supplier shipments, but the new contract specifies a singular payment with one invoiceRef/amount. Asked: retain `payment` containing aggregate status/amount plus shipment entries, or append a `payments` array? Do not choose without the owner's response. Sales shape is unambiguous, but the contract/codegen should change together after resolution.
- Migration270 adds `erp.order_imports.payment_changed_at`; all implemented invoice transitions mark matching sales/purchase acknowledgement rows through composition. The real feed changed/reack test passes.
- **269 and270 have been applied to the NEW disposable database and are immutable.** 268 stays reserved for signals. Next free schema number is271.
- The old `dawa24_test` at15439 has a265 checksum mismatch. No checksum or existing applied migration was edited. Created **dawa24_stryve_override_test** on the same local Postgres instance and applied all current migrations there. Use `TEST_DATABASE_URL=postgres://dawa24_app:dawa24_app_change_me@127.0.0.1:15439/dawa24_stryve_override_test?sslmode=disable` for the verified restricted-role tests.
- US2 security checkpoint report: docs/security/security-reviews/2026-11-29-stryve-us2-staged.md, no open High/Critical. It used a temporary Git index and the checked-in extension's real diff summarizer via Node; normal user staging unchanged. No commit, push or branch change.
- Continue the pending ERP decision, T070/T072, then US5–US8/polish. Full UI/commerce baseline failures documented below remain unrelated. Keep the runtime flag off until all required work/go-live evidence exists.

## Continuation update — Codex, 2026-11-29

This update supersedes the run-1 state below where it differs.

- T046 and T054 are now complete. The real website handler and ERP decider race
  against Postgres and produce exactly one invoice/create job; negotiation
  acceptance uses the same transactional hook. API and UI repositories register it.
- T053 is **partially implemented, still unchecked**: acceptance snapshot, unique
  invoice/job, encrypted return token, audit/history, off/suspended/disconnected
  cases, and atomic resumption after reconnect promotion work. Supplier warning and
  buyer per-shipment method-switch UI remain with the unbuilt payment surfaces.
- Both US1 Medium follow-ups are implemented: every reconnect waits 24 h; pending
  reconnect credentials survive purge; promotion activates the connection. Server
  and worker share Redis rolling budgets, per-connection budgets and upstream pauses,
  with a local shadow/fallback during outages.
- Owner decisions this chat: **60 requests/minute, 15 reserved for buyer calls**, both
  globally and per connection; **encrypt the return token in the durable create job**.
  The invoice stores only its hash. Job uniqueness uses invoice ID alone. The AAD is
  `supplierpay.invoice:<supplier_org_id>:<invoice_id>:return_token`. Keep old keys
  until queued/retrying jobs no longer reference them.
- A shared lazy transaction enqueuer now lives in `internal/platform/queue/lazy.go`;
  ERP uses it too, replacing the identical private server implementation.
- Integration Postgres is now on **15439**, using the same data directory and role.
  Windows refused binding 54329. Redis test container `dawa24-stryve-redis-test`
  listens on `127.0.0.1:16379` (Redis 7 Alpine, throwaway, no persistence).
- No new migrations, commit, push, or branch switch. 268 remains reserved for US8.
- **Resolved design question for T048/T055 (owner, continuation)**: strict reference adoption requires
  validating an exact supplier reference and a payment redirect. The documented
  check-status response and current `stryve.StatusResult` expose only invoice ID
  and status. Asked the owner whether to add optional `supplier_reference` and
  `redirect_url`, adopting only when both are present and validated, and otherwise
  leaving preparing plus an alert. The owner selected this optional-fields,
  fail-closed approach and authorized continuing implementation. Do not silently
  adopt based only on a successful lookup.

Verification results are recorded in quickstart.md under Results. The feature is
still incomplete; keep the runtime flag off until the remaining tasks are complete.

## 1. Where things stand

| Item | State |
|---|---|
| Spec / plan / research / data-model / contracts / quickstart | Final (rev. after Stryve PDF guide). Source of truth. |
| tasks.md | 107 tasks. **T001–T045 done and marked `[x]`** (Phases 1–3: setup, foundation, US1 supplier connection). **Next: T046** (Phase 4, US2). |
| Git | Branch `main`, **nothing committed**. ~53 changed/new files. Before committing: create a branch (e.g. `feature/003-stryve`), commit only when the owner asks. |
| Build | `go build ./...` and `go vet` on new packages clean (verified 2026-11-29). |
| Tests | `secretbox`, `stryve`, `stryvegate`, `supplierpay`, `supplierpay/postgres`, `./test/` all pass (verified 2026-11-29). |
| Security | US1 checkpoint review: `docs/security/security-reviews/2026-11-29-stryve-us1-staged.md` — no High/Critical; **2 Medium open** (see §5). |

## 2. Reading order (do not skip)

1. `AGENTS.md` (repo rules). **Exception:** the owner overrode rule 6 — ignore the
   400-line file limit; skip `make check-file-size`.
2. `.specify/memory/constitution.md`
3. `specs/003-stryve-supplier-payments/plan.md` → section "Executor guide" (build order,
   invariants, verification commands).
4. `research.md` — especially **R17 (must not change)**, R18 (gaps in Stryve's doc), R19
   (signals/callback), R3 (signature, now confirmed).
5. `data-model.md`, `contracts/stryve-outbound.md`, `contracts/stryve-inbound.md`,
   `contracts/ui-routes.md`, `contracts/erp-api.md`
6. `tasks.md` from T046 on, and `quickstart.md` (tests that must exist).
7. Security reviews in `docs/security/security-reviews/2026-11-29-stryve-*.md`.

## 3. How to continue

- Work phase by phase: **US2 (T046–T063)** next. T063 is a security checkpoint: review the
  US2 changes and write `docs/security/security-reviews/<date>-stryve-us2-staged.md`; fix
  any High/Critical before US3.
- Tests first in each story (they must fail, then pass). Mark each finished task `[x]`.
- Then US3 (T064–T069) → US4 → US5 → US6 → US7 → US8 (T089–T099) → Polish (T100–T107).
- If code contradicts plan/research, stop that task and record it; do not guess.

## 4. Environment (Windows dev machine)

- C: drive is full. Before **every** Go command (PowerShell):
  `$env:GOTMPDIR='F:\gotmp'; $env:TMP='F:\gotmp'; $env:TEMP='F:\gotmp'`
- Throwaway Postgres 18 for integration tests: data dir `F:\gotmp\pgdata`, port **54329**,
  app role `dawa24_app`, DB `dawa24_test`, migrated with `go run ./cmd/cli migrate`.
  `TEST_DATABASE_URL=postgres://dawa24_app:dawa24_app_change_me@127.0.0.1:54329/dawa24_test?sslmode=disable`
  (local test-only credentials). Start: `pg_ctl -D F:\gotmp\pgdata start`; stop:
  `pg_ctl -D F:\gotmp\pgdata stop`.
- Run `templ generate` after editing any `.templ` file.
- Known failures that are **not** caused by this feature (ignore unless asked):
  `TestHomepageCriticalCSSIsCurrent`; `cmd/server` `TestRouterERPRealWiring` (needs
  `TEST_REDIS_URL`) and `TestTelegramEndToEnd` (needs a superuser role);
  `queue/TestNewInsertOnly` when the DB env var is set; two `internal/ui` e2e tests on the
  app role.

## 5. Open items to handle (in this order)

1. **Fix before US2 ends (Medium, US1 review #1):** reconnecting after a disconnect skips
   the 24-hour hold. Treat reconnect after disconnect as a *replace* (pending + 24 h +
   alerts) whenever the organization has ever had a connection; add a test.
2. **Fix before production (Medium, US1 review #2):** the Stryve rate limiter is
   in-memory per process; server and worker each have their own budget. Share the
   global and per-connection budgets through Redis (existing `internal/platform/cache`),
   keep the in-memory one as fallback; add a test.
3. **Run-1 agent's question about `check-number` / `send-for-signup` — resolved:** Stryve's
   Bruno export shows both answers **with** `"success": true` (e.g. `{"success": true,
   "message": "Number checked successfully", "is_stryve_user": false}`). Keep the
   `success == true` rule for every call.
4. Disconnect with "cancel unpaid" only flags invoices until the cancel job exists (US5,
   T077). Wire it when doing US5.
5. Extras added in run 1 beyond the plan (keep them, they are documented in code):
   `credential_versions.token_key_id`, `invoices.last_error_code/last_error_at`,
   UPDATE/DELETE revoked on `invoice_events`, package `internal/platform/logredact`.
6. Migrations used: 265, 266, 267. **Next free number is 268** and it is reserved for
   US8 (`268_supplierpay_signals`). If US2–US7 need a schema change, use 269+ and update
   data-model.md. Never edit an applied migration.

## 6. Facts confirmed with Stryve's documents

Two documents from the owner (not in the repo; do not add them — the Bruno export contains
what may be real client credentials):
- Bruno export "Stryve | Suppliers Payment Integration v1 1" (endpoints and examples).
- PDF guide "Suppliers Payment Integration v1.1".

Confirmed: signature = `base64(HMAC-SHA256(SecretKey, "f1=v1,f2=v2,..."))` in
`signed_field_names` order (official vector pinned in
`internal/platform/stryve/signer_test.go`). Three supplier credentials: Client ID, Client
Secret, Secret Key. Return link carries signed GET params; optional server-to-server
callback exists (both = check triggers only, research R19).

Still open with Stryve (go-live checklist in quickstart.md; defaults are already
designed, do not block on them): cancel success answer; rate limit per client or per IP;
decimals in `amount`; timezone/window of `transaction_time`/`timestamp`; return field
name `stryve_reference` vs `stryve_invoice_id`; whether `send-for-signup` sends an SMS;
probe "not found" answer; production base URL; legal permission (company owner).

## 7. Non-negotiables (summary of R17 + invariants)

- Paid **only** from `check-status` for our `stryve_invoice_id` with `success == true`
  and `status == "paid"`; never from return/callback; blocked while `amount_review`.
- No Stryve call inside a DB transaction; acceptance never waits on Stryve.
- Never log or render credentials, tokens, Stryve bodies, signatures, return query
  strings or full mobile numbers. Canary leak test must keep passing.
- No CSP changes, no iframes, browser never calls Stryve (only top-level navigation via
  `/go` with `data-href`).
- Buyer mobile number only in `supplierpay.buyer_numbers`, looked up only after Pay; never
  sent in the create call.
- Money via `internal/shared/money`, never float. Tenant queries via `db.InTx/InReadTx`;
  `AsSystem` only in `jobs_repo.go`, `admin_repo.go`, `webhook_repo.go`.
- No module-to-module imports; wire through `cmd/server`.
- All user-facing strings bilingual ar/en.
- Do not commit, push, or switch branches unless the owner asks.

## 8. Verification before saying a phase is done

```powershell
$env:GOTMPDIR='F:\gotmp'; $env:TMP='F:\gotmp'; $env:TEMP='F:\gotmp'
go build ./...
go vet ./internal/platform/secretbox/... ./internal/platform/stryve/... ./internal/platform/stryvegate/... ./internal/modules/supplierpay/... ./cmd/...
go test ./internal/platform/... ./internal/modules/supplierpay/... -count=1
go test ./internal/ui/ -run 'Stryve|Payment|Checkout|RouteGuard' -count=1
go test ./test/ -run 'Boundaries|CSP|Markup|Isolation' -count=1
```
(The full list is in plan.md "Executor guide" → 3.)

# Audit 2026-12: fix report

Date: 2026-12-16. Source: `docs/audit/2026-12-audit.md`. Nothing is committed or pushed.

Five agents were cut off by a restart and left partial, unverified edits. Every uncommitted change was read again. What was correct was kept and finished; the rest was fixed. Money assertions in the tests are exact.

**What was not run.** No database was available (Docker off), so every test that needs `TEST_DATABASE_URL` skipped: `test/integration/*`, the `*_integration_test.go` files and the SQL-level behaviour of all migrations below. Everything marked "unverified" depends on that.

## Totals

28 findings (L6 is merged into M9): 24 fixed, 3 partly fixed (M4, M5, L3), 1 not fixed (L11).

## Findings

### Promo (H1, M2, H4, L1, L13, L2)

| ID | Status | What changed | Tests | Unverified |
|---|---|---|---|---|
| H1 | fixed | `promo/postgres/sponsorship.go:363` cancel is `status='cancelled', admin_status='cancelled' WHERE ... status='pending' AND admin_status='pending' RETURNING`, and refunds in the same transaction only when that UPDATE matched. `promo/sponsorship.go` adds `AdminCancelled` and `WithdrawalRefund`. Migration 276 allows `cancelled`, moves already-cancelled rows to it, relabels duplicate refund entries, and adds the unique index `sponsorship_credit_entries_refund_once`. | `sponsorship_refund_once_test.go`, `sponsorship_credits_test.go` (cancel twice refunds once; failed refund rolls the cancel back) | migration 276 and the SQL |
| M2 | fixed | `sponsorship.go:223` reject is guarded (`admin_status IN ('pending','approved') AND status IN ('pending','active')`) and refunds in the same transaction; `ActivateSponsorshipRequest` only activates a `pending/pending` row. `sponsorship_moderation.go` mirrors it. | same files, `promo/http` and `ui` fixtures updated to carry `Status` | SQL |
| H4 | fixed | `promo/ads_service.go:108` `UpdateAd` is the single rule for web and JSON API: dates, duration, `is_active`, `admin_status` always come from the stored row; an approved ad's change goes to `SubmitAdEditRequest`. `CreateAd` (line 68) ignores caller dates and accepts only 7/15/30/60 days. | `promo/ads_vendor_rules_test.go` | none (pure Go) |
| L1 | fixed | `ValidateAdTargetURL` (local path only) on create, update and edit request; `promo_revenue.templ:1292` uses `templ.URL`; `_templ.go` regenerated. | `ads_vendor_rules_test.go` (javascript:, //host, https, newline) | |
| L13 | fixed | `SubmitAdEditRequest` (line 249) requires the ad's `organization_id` to equal the caller's; the web handler no longer lets a NULL-org ad through. | `ads_vendor_rules_test.go` | |
| L2 | fixed | `ui/vendor_branch_handlers.go` runs `mapsurl.Clean` on both handlers; `vendor_branches.templ:147` uses `templ.URL`. | existing `mapsurl` tests; no new handler test | |

### Billing (H2, M1, L9, L7 refund goroutine)

| ID | Status | What changed | Tests | Unverified |
|---|---|---|---|---|
| H2 | fixed | New `billing/deposit_review.go` (`DepositReviewPin`: amount + `updated_at`). The approve form (`admin_finance_deposits.templ`) posts `reviewed_amount` and `reviewed_updated_at`; `ui/admin_finance_actions.go` parses them (missing = refused); `AdminApproveDepositRequest` (`postgres/admin_deposits_repo.go:167`) checks them under the row lock and returns `deposit.changed_since_review`. | `billing/reversal_test.go` (pin check, parse), `deposit_workflow_test.go` (edit after review is refused, wallet untouched) | SQL path |
| M1 | fixed | New `billing/reversal.go` `PlanReversal`; `postgres/admin_refunds_repo.go` inserts the compensating row with the opposite sign. A credit is debited back; a debit that would go negative or into pending-withdrawal money is refused. Owner question still open: if "refund deposit" must also pay the payer outside the wallet, that is a separate feature. | `TestPlanReversal` (8 cases, exact minor units) | SQL path; `test/integration/wallet_refund_test.go` unchanged and skipped |
| L9 | fixed | `deposit_payment_service.go:154` logs `MaskDestination` (last four digits). | `TestMaskDestination` | |
| L7 (goroutine) | fixed | `ui/admin_finance_refunds_handlers.go:51` uses `h.safeGo`; the notification gets `Amount.Abs()`. | build/vet | |

### Commerce (H3, M6, M9, L11, L7 order cancel)

| ID | Status | What changed | Tests | Unverified |
|---|---|---|---|---|
| H3 | fixed | `commerce/order_status.go:62` `ChargesWalletOnEntry`; `postgres/fulfilment.go:130` charges an uncharged wallet shipment on its first move into any accepted state (not only `confirmed`), same transaction, same idempotency key (`DebitOrderShipment`). Funds short refuses and the shipment stays. `ui` `walletChargeDue` (vendor, admin and ERP paths) resolves the payer and pre-checks funds. `delivery_verification_repo.go` also refuses a PIN delivery of a never-charged wallet shipment. Exported signatures unchanged. | `order_status_wallet_test.go` walks every allowed edge of the graph; `ui` `TestWalletChargeDue`; `TestErpDecideWalletConfirmChargesAndRejectDoesNot`; `commerce/postgres/wallet_edges_integration_test.go` (real DB, skipped) | the integration test |
| M6 | fixed | `Order.ConsumeCart` / `CheckoutInput.ConsumeCart`; `postgres/orders.go:371` `claimCart` locks the cart row, refuses an empty cart (`checkout.cart_already_submitted`) and empties it in the order transaction. Set by the website checkout and the assistant (`placeCheckout`); not by REST or negotiation. | `checkout_consume_cart_test.go` (second submit refused, REST path never claims) | the SQL lock itself |
| M9 | fixed | `ui/customer_order_negotiate_handlers.go:21`: a negotiation needs an active, negotiable variant; the supplier comes from the variant (form `vendor_org_id` ignored); the branch must belong to the buyer. | `customer_order_negotiate_checks_test.go`; `website_negotiation_regression_test.go` updated to wire catalog and org fakes | |
| L11 | **not fixed** | `/tracking` is a deliberately public feature ("track without signing in"). Making it login-only, or adding a token, changes the product. It is already limited to 30 requests a minute per IP and shows only number, status and creation time. Needs an owner decision. | | |
| L7 (cancel) | fixed | `postgres/orders_query_repo.go:242` a failed shipment-cancel is now an error that rolls the cancel back. | build | |

### Identity, org, HR (H6, M3, M10, L3, L4, L10, L12)

| ID | Status | What changed | Tests | Unverified |
|---|---|---|---|---|
| H6 | fixed | `org/member_guard.go:28` `AssignableRole`, `AddMemberGuarded`, `UpdateMemberRoleGuarded`, `RemoveMemberGuarded`; the three API handlers use them. Role must be one of the org's roles, never the owner role, never above the caller's permissions; the owner membership is untouchable (also via the add upsert). | `org/member_guard_test.go`; `org/http/org_members_takeover_test.go` (9 refused cases through HTTP, nothing written; allowed case still works) | |
| L12 | fixed | `org/service_approval.go:56` `RegisterOrganizationForCreator`: caller becomes owner, `credit_limit` and `payment_terms_days` discarded, staff and existing members refused, ownerless org rolled back. | `TestRegisterOrgIgnoresFinancialFields`, `TestRegisterOrganizationForCreator` | |
| M3 | fixed | `identity/service.go:219` a locked account answers the right and wrong password with the same `ErrInvalidCredentials`; guesses during the lock are still not counted. `service_test.go` updated. | `auth_hardening_test.go` | |
| L4 | fixed | `identity/service_mfa_verify.go:100`: TOTP step is stored and a code from a used step is refused (`MatchTOTPStep`, `last_totp_step`, migration 277); recovery codes are consumed by compare-and-swap. Through the optional `MFAFactorStore` interface that the Postgres repo implements, so no existing stub changed. | `TestTOTPCodeCannotBeReplayed`, `TestRecoveryCodeIsSingleUse` (8 racing goroutines, `-race`) | migration 277 and the two UPDATEs |
| L3 | partly | `ui/auth_email_handlers.go:70`: `send-otp` answers a registered address exactly like a new one (and emails the owner, rate-limited). The register form now says "already registered" only after the email token proves inbox ownership. When `requireEmailVerification` is off the register form still tells; that needs email-first signup and is an owner decision. | `TestSendEmailOTPDoesNotRevealARegisteredAddress` | |
| M10 | fixed | `hr/http/handlers.go:34` reads need a team-view/HR permission; salaries are zero unless the caller manages the team or HR. | `employee_read_gate_test.go` | |
| L10 | fixed | New `ui/tenant_roles_limits.go`: create/update grant only the editor's own permissions (existing permissions the editor lacks are kept on edit); role assignment is bounded the same way and never gives the owner role. | `tenant_roles_limits_test.go` | |

### RLS, chat, attachments, console (M4, M5, M7, M8, H5, L5, L8)

| ID | Status | What changed | Tests | Unverified |
|---|---|---|---|---|
| M7 | fixed for new conversations | Migration 272 adds `chat.conversations.counterparty_org_id`; `chat/postgres/repository.go:34` writes and reads it, lists by it, upserts read state per user, counts unread without needing a participant row. Conversations created before 272 have no counterparty and stay one-sided. | `chat/counterparty_test.go` | SQL, policies |
| M4 | partly | Migration 272 replaces the three chat `USING (true)` policies; 273 replaces `platform_admin.document_requests` and `promo.special_offers` (+ products, locations). Before writing them every query was checked: document_requests and special_offers are only touched under `AsSystem`. **Left as is, deliberately:** `org.review_criteria` (global lookup, no org column), `org.review_ratings` (public scores), `org.branch_institutional_works` (buyer-offer coverage reads suppliers' branch categories), `hr.job_seeker_profiles` (employers browse them; who may see CVs is an owner decision). None has an `organization_id` column. | catalogue test below | policies unverified |
| M5 | partly | Migration 274 enables and forces RLS on six of the seven tables: `wallet_withdrawals`, `user_plan_histories`, `decision_memory_preferences`, `session_plan_requests`, `account_deletion_requests`, `user_plan_temparte_warehouses` (all callers verified as `AsSystem`, or no callers). Strict `tenant_visible`: a row with no org is visible to the system context only. **Not done: `platform.import_runs`.** It has about thirty call sites mixing request tenant and `AsSystem` (the admin temp-warehouse screens create runs for the acting admin); a wrong policy would stop imports. Verify on a dev database, then add it. | `test/integration/rls_catalog_test.go` | policies unverified |
| (test) | added | `rls_catalog_test.go` fails when a table with an `organization_id` column lacks RLS, lacks FORCE, or has a `true` policy. Allowlist: the four system-only tables the audit names, plus `platform.import_runs` marked "pending". A second test flags allowlist entries that no longer apply. Needs a database to run. | | not run |
| M8 | fixed | `attachments/document_requests_service.go:134` `CanDeleteDocument`: platform admin always; otherwise denied for NULL uploader and for licence/KYC document types; the uploader may delete their own; same-org members only with `pharmacy.document.manage` / `vendor.document.manage` (or owner). | `delete_authz_test.go` (10 cases) | whether NULL-`user_id` rows exist in imported data |
| H5 | fixed (code) | New config `SQL_CONSOLE_DATABASE_URL`; the console has its own pool (`cmd/server/deps.go`, max two connections) logging in as the read-only LOGIN role `dawa24_sql_console_login`. `ExecuteSQL` (`sql_console_repo.go:41`) no longer runs in `AsSystem` and no longer `SET ROLE`s; unset it answers a bilingual "not configured". The server refuses to start if the console URL uses the app's user. Denylist kept as a courtesy. Docs and script: `deploy/hostinger/SQL_CONSOLE.md`, `sql-console-role.sh`, `.env.example`, both compose files. | `TestSQLConsoleRefusesWhenNotConfigured`; integration test extended with the dynamic-SQL escape (needs `TEST_SQL_CONSOLE_DATABASE_URL`) | **PostgreSQL behaviour of `query_to_xml` was never run**; run the integration test on a dev DB first |
| L5 | fixed | `ingest/images.go:38` blocks `100.64.0.0/10`, `198.18.0.0/15`, `64:ff9b::/96`. | `TestSSRFBlocksSharedAndTranslationRanges` (boundaries) | |
| L8 | fixed | `catalog/importjobs/stage_saving.go:240` `savingRowTotalMinor` uses `money.Amount.MulQuantity` (rounds half away from zero). | `stage_saving_test.go` | |

## ERP

- **a)** `internal/modules/erp/http/sync_contract_test.go` now imports `erp`; it builds and passes. `limits.go` re-formatted.
- **b)** Docs updated for the 60,000 limits and the new sales `state=new` meaning:
  - `openapi.yaml`: `OrderLimit` (max/default 60000), items and links `limit` (max/default 60000), example `page.limit`, sales endpoint description, and a new `SalesOrderState` parameter used by `GET /orders/sales` only. Purchase orders keep `OrderState`, because their rule did not change. `closed` is documented as not a filter value; it is returned only by `all`.
  - `docs/erp-api/index.html`: the pagination text, the state table, the order parameters, the limits table, the sales endpoint description. The inline script passes `node --check`.
  - Postman regenerated with `oas2postman.py` (15 requests, 61 saved replies). The script had no hard-coded 1000/500 page texts; the ack limit (500) and smart-order limits (5000) are correct and stay.
  - `docs/modules/erp.md`: new section "List limits and sales `state=new` (2026-12-16)" and the old line marked superseded for sales.
- **c)** Accept/reject with the commerce changes: `ErpDecideShipment` goes through `transitionVendorShipmentBy`, so it uses the new `walletChargeDue` and the repository rule. Confirmed: `go test ./internal/ui -run TestErpDecide` passes (confirm charges the buyer's wallet user, shortfall is `ERP_WALLET_INSUFFICIENT` and writes nothing, reject moves no money, repeat answers `already_confirmed` / `already_rejected`, non-pending is a state conflict). New: `TestErpDecideWalletConfirmChargesAndRejectDoesNot`. Tests that go through the real repositories already exist in `test/integration/erp_decide_test.go` (confirm charges 1093.80 exactly once, reject refunds nothing for a never-charged shipment, repeats) but could not run here. A rejection can only apply to a pending shipment, which was never charged, so there is no refund to make through this path; a charged shipment answers `ERP_ORDER_STATE_CONFLICT`, as before.

## Deploy steps

Migrations are `272`, `273`, `274`, `276`, `277` (`275` is unused). All are wrapped in `BEGIN/COMMIT`, have a down, and are backward compatible with the running image (new nullable columns, policies that only follow what queries already filter on, a widened CHECK). Apply with `cli migrate` as the schema owner before promoting the image.

1. Back up the database. Apply migrations 272–277.
2. Smoke-check after 272/273/274 on a staging copy (policies are the part nobody could run): open `/messages` as a pharmacy and as its supplier, an admin documents page, an admin finance wallet and withdrawals page, the supplier cart with a bundle line. A page that suddenly shows nothing means a policy hid rows: roll that migration back with its `.down.sql`.
3. Run `go test ./test/integration/ -run 'RLS|Catalog'` against a `dawa24_app` connection (the `rls_catalog_test.go` result lists every tenant table that is still unprotected).
4. **H5, SQL console** (see `deploy/hostinger/SQL_CONSOLE.md`):
   1. With migration 217 present, as the database owner: `SQL_CONSOLE_DB_PASSWORD='<24+ chars>' POSTGRES_USER=... POSTGRES_DB=... ./deploy/hostinger/sql-console-role.sh`. It creates `dawa24_sql_console_login` (LOGIN, `BYPASSRLS`, read-only, 5 connections), grants it `dawa24_sql_console`, and sets `default_transaction_read_only` and a 15 s timeout.
   2. Put `SQL_CONSOLE_DATABASE_URL=postgres://dawa24_sql_console_login:<password>@postgres:5432/<db>?sslmode=disable` in the host `.env`. Until it is set the console shows "not configured".
   3. Deploy the image. Then run `TEST_SQL_CONSOLE_DATABASE_URL=... go test ./internal/modules/platform_admin/postgres -run SQLConsole` and try `SELECT password_hash FROM identity.users` in the console (must be refused).
   4. Only after the new image is live everywhere: `REVOKE dawa24_sql_console FROM dawa24_app;`. Running it earlier breaks the old image's console.
5. Migration 276 relabels duplicate refund entries it finds (reason `adjustment`, note appended) so the unique index can be built. Check the ledger for rows with that note after applying: those are credits the old bug refunded twice, and finance may want to reconcile them.
6. Rollback of any migration: its `.down.sql`. 272/273/274 downs restore the open policies (re-opening M4/M5).

## Final check results

| Check | Result |
|---|---|
| `gofmt -l` on changed files | clean (a few untouched files outside this work are CRLF or were already unformatted, e.g. `ui/pages/order_payment_settled_test.go`) |
| `go build ./...` | clean |
| `go vet ./...` | clean |
| `go test ./...` | all packages pass except `test` → `TestUIRoutesAreAudienceGated` (`RegisterStryveWebhookRoutes`), the known failure, left alone |
| `golangci-lint run` on the 28 changed packages | 32 issues, none new from this work after fixes: `errcheck 3, errorlint 5, noctx 3, staticcheck 9, unused 9`, all in untouched or ERP code (`erp/sync_resolve.go`, `erp/*_test.go`, `platform/config/stryve.go`, `billing/platform_method_rules.go`, `ui/erp_*`). The three gofmt reports were CRLF files and were reformatted. |
| Integration tests (`test/integration`, `*_integration_test.go`, real-DB postgres tests) | skipped: no `TEST_DATABASE_URL` |
| `node --check` on the ERP docs script | OK |

Side effects to know about:
- `internal/ui/static/critical/home.sha256` was recomputed. That hash covers every `.templ` file, and three templates were edited (class names untouched, so the homepage critical CSS itself is unchanged). `scripts/pagespeed/critical.cjs` was not run; regenerate it if a template change ever touches the homepage.
- Several previously CRLF Go files were rewritten LF by `gofmt -w` (git already normalizes them).
- `.gitignore`d or generated files: `_templ.go` for `promo_revenue`, `vendor_branches` and `admin_finance_deposits` were regenerated with `templ generate -f`.

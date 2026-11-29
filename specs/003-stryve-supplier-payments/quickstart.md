# Quickstart: validating Pay Suppliers With Stryve

Validation guide, not implementation. See [data-model.md](data-model.md) and
[contracts/](contracts/) for shapes.

## Prerequisites

- Local stack running (`docker compose -f docker-compose.dev.yml up`), migrations applied.
- Env (test values only, never real ones in the repo):
  - `STRYVE_ENABLED=true`
  - `STRYVE_BASE_URL=` the Stryve **test** environment (or the local fake below)
  - `SECRETS_ENCRYPTION_KEYS=v1:<base64 of 32 random bytes>`, `SECRETS_ACTIVE_KEY_ID=v1`
    (production: `SECRETS_ENCRYPTION_KEYS_FILE=/run/secrets/dawa24_secrets_keys` instead)
- Admin enables `stryve.enabled` in /admin/payments/stryve and the `stryve` payment
  method for checkout.
- A Stryve test supplier account (client ID, secret, signing key) and a Stryve test buyer
  account, both from Stryve.

## Automated checks (must all pass)

```powershell
go test ./internal/platform/secretbox/... ./internal/platform/stryve/... ./internal/modules/supplierpay/...
go test ./internal/modules/erp/... ./internal/modules/commerce/... ./internal/ui/ -run 'Stryve|Payment|Checkout|RouteGuard'
go test ./test/ -run 'Boundaries|CSP|Markup|Isolation'
```

The suites include, at minimum:
- **Secret leak test**: connect with known canary secrets, drive every page, API, export,
  notification, audit and log path, assert the canaries never appear (SC-004).
- **Forged return test**: hit the return URL with random, foreign and replayed tokens;
  assert no state change and identical responses (SC-005).
- **Isolation tests** for every `supplierpay` table (SC-006).
- **Concurrency test**: accept the same shipment from web and ERP in parallel; exactly
  one invoice (SC-009).
- **Stryve down test** (fake returns 5xx/timeouts): checkout with other methods and
  shipment acceptance still succeed (SC-008).
- **Signature test vectors** for the signer, and a fake Stryve that verifies signatures.
- **Money exactness**: amounts like 0.10, 1234.55, 99999.99 round-trip exactly.
- **Redirect host test**: redirect_url with another host, http, userinfo, or `//` is refused.
- **Payout change test**: connect/replace/disconnect without the current password (or
  TOTP when MFA is on) is refused; a replace stays pending 24 h and new invoices use the
  old credentials until then; cancel removes it; all managers get in-app + email alerts.
- **Buyer number privacy test**: no supplier-side page, export, ERP read or query
  returns the buyer's mobile number; no lookup happens before the buyer presses Pay.
- **Connection probe fail-closed test**: fake Stryve returning 500, timeout, HTML, or
  `success:true` → nothing saved.
- **Reference test**: supplier_reference has the random suffix; a pre-existing Stryve
  invoice with a different reference is never adopted.
- **Log redaction test**: return-URL and webhook paths are redacted and the return query
  string is dropped in request logs.
- **Signal tests** (User Story 8): signed return and callback with the official vector
  format → one check, never paid by itself; wrong signature, field list without `amount`
  or `paid`, another supplier's reference, unknown callback token → no state change and a
  neutral answer; amount mismatch → admin alert and `amount_review`; 20 identical
  callbacks → one Stryve check per minute; raw callback body never stored or logged.

## Manual end-to-end (Stryve test environment)

1. As supplier A (owner): Settings → Payments → Stryve, enter test credentials →
   "Connected", masked ID shown; reload: fields empty.
2. Enter a wrong signing key → "Signature rejected by Stryve", nothing saved.
3. As buyer: cart with supplier A only → checkout shows "Pay with Stryve"; add a product
   from non-Stryve supplier B → option hidden with the reason.
4. Place the order with Stryve → shipment shows "Payment opens when the supplier accepts".
5. As supplier A: accept the shipment (also try via `POST /erp/v1/orders/sales/{n}/status`).
6. As buyer: notification arrives; press "Pay with Stryve" → number found automatically
   (or asked) → Stryve page opens in the same tab → pay in Stryve test → returns →
   shipment "Paid" within a minute; supplier and ERP `payment.status=paid`.
7. Cancel an accepted unpaid shipment → invoice cancelled at Stryve, Pay button gone.
8. Cancel a paid shipment → "Refund due" on both sides; supplier marks refunded.
9. Admin: switch Stryve off → checkout hides it; open invoice still payable. Suspend
   supplier A → supplier sees the reason.
10. As supplier A: create the callback address, paste it into the Stryve test portal; as
    buyer, pay and close the tab before returning → shipment "Paid" within a minute.
11. Browser console on every page above: zero CSP violations (SC-007).

## Results — 2026-11-29 continuation

- Requirements checklist: 16/16 complete.
- `go build ./...`: passed.
- `go vet` for supplierpay, stryve, queue, supplierpayports, server and worker: passed.
- Supplierpay unit and real Postgres tests, secretbox, Stryve client, stryvegate,
  config and supplierpayports: passed. Postgres used the restricted `dawa24_app`
  role at `127.0.0.1:15439` (the prior port was unavailable on Windows).
- Real website/ERP concurrent acceptance and negotiation acceptance: passed.
  Tests also cover invoice/job rollback, the exact shipment total, encrypted job
  token/hash agreement and AAD binding, connection off/suspended/disconnected,
  and resumption only after the reconnect hold.
- Redis limiter concurrency: passed with Redis 7 at `127.0.0.1:16379`; two limiter
  instances share global/per-connection budgets, the 15 buyer reserve and pauses.
  The disconnected-cache memory fallback passed too.
- Repository boundary/CSP/markup/isolation gate selection: passed.
- Full commerce/UI selections are not green on this restricted-role database.
  Commerce failures (history/shipment/cart/line visibility, branch quota and
  quote RLS) reproduce on unchanged HEAD `e232a17` in a detached worktree.
  UI subscription/wallet/vendor-payment fixture failures also reproduce on the
  same baseline (the wallet case's failing fixture step varies between runs).
  The focused `Stryve|ErpDecide` UI selection passes. No production changes were
  made to address these unrelated fixture failures.
- Browser checks and real Stryve E2E have not run; payment workers and buyer UI
  are not complete. T046/T054 are done; T053 is partial; US2 is not complete.

## Go-live checklist (owner)

- [ ] Company owner confirms with Stryve that Dawa24 may create invoices with each
      supplier's credentials (legal/commercial; research R14).
- [x] Signed-string format confirmed by Stryve's PDF guide v1.1 (official vector matches).
- [ ] Stryve confirms the production base URL, and whether the return signature field is
      `stryve_reference` or `stryve_invoice_id`.
- [ ] Stryve answers the document gaps (research R18): the cancel success answer and
      cancelling a paid invoice; whether 60/min is per client or per IP; amount format
      (`10` or `10.00`); time window for `timestamp`/`transaction_time`; whether
      `send-for-signup` sends an SMS; other invoice status values.
- [ ] Stryve rotates the client ID/secret that appear in its shared v1.1 document, if
      they are real.
- [ ] Production `SECRETS_ENCRYPTION_KEYS` generated and stored outside the repo and
      backups; key rotation rehearsed with the CLI command.
- [ ] Security review of the implementation (speckit security-review) passed.

## Results — US2/US3 and independent US4 continuation (2026-11-29)

Supersedes the earlier incomplete-US2 note. US2 including the security checkpoint is complete; US3 is complete; supplier display/check and ERP change tracking are implemented. The purchase-feed payment shape awaits the owner's answer; US5–US8 and polish remain.

- Fresh restricted-role database `dawa24_stryve_override_test` at15439, migrations through270. The old disposable database265 checksum mismatch was not bypassed.
- Supplierpay unit/real Postgres suite, Stryve HTTP/fake tests, UI Stryve selection including buyer/supplier access/CSRF/full-page credential canary, website/ERP acceptance and mixed-method settlement race all pass.
- Number resolution/privacy and DB concurrent quotas pass. Wallet fallback charges once, refunds exact1234.55, and manual partial/full receipts and COD collection preserve other shipment payments.
- ERP sales and purchase state=changed/reacknowledgement test passes for a payment-only transition.
- Build, targeted vet, commerce delivery/wallet selection and boundary/CSP/markup/isolation selection pass. Final validation is repeated after documentation/source formatting; any failure will be recorded here.
- Browser visual/CSP runs and real Stryve end-to-end are still outstanding. No full-suite green claim is made; earlier baseline failures remain documented above.

US6/US7 continuation: restricted-role Postgres admin lifecycle and payment-method lifecycle passed; UI Stryve/access/CSRF/canary and checkout/payment page tests passed. Used manual methods archive with before/after audit; integrated methods reject deletion and account fields. Settlement wording requires actual paid status. US8 and final release checks remain incomplete.

## Results - final run (2026-11-29)

**T105 verification block** (restricted-role DB `dawa24_stryve_override_test` on 15439, Redis test container on 16379):
`go build ./...` clean; `go vet` of the feature packages and `./cmd/...` clean; `go test ./internal/modules/supplierpay/... ./internal/modules/erp/... ./internal/modules/identity/... ./cmd/cli ./cmd/etl ./cmd/worker ./test/ -run 'Boundaries|CSP|Markup|Isolation'` and every `internal/platform/...` package except one pre-existing failure pass; `go test ./internal/ui/ -run 'Stryve|Payment|Checkout|RouteGuard|ERP'` passes for every Stryve test. Remaining red is pre-existing and unrelated (reproduces on HEAD e232a17): `platform/queue TestNewInsertOnly`; `billing/postgres TestFailedSubscriptionDebitLeavesNoActiveSubscription`; `commerce/postgres` history, shipment, cart, quote RLS, branch quota fixtures; `ui` `TestTenantSubscriptionCheckoutSubmit_UpgradesAndDeductsWallet`, `TestTenantWallet_SavedPaymentMethods_AutoWiring_E2E`, `TestVendorPaymentsLifecycle_E2E`; `cmd/server TestTelegramEndToEnd` (needs a superuser role).

**T103** canary leak test passes across vendor, buyer, ERP, notifications, e-mail, audit, slog and credential columns, including the callback URL and a signal signature.

**T104 browser check: NOT performed.** No browser session was run against a dev server (no seeded vendor/buyer/admin login or Stryve fake with invoices was set up in this run). What was checked instead: CSP, markup and boundary tests in `./test/` (pass), the full-page canary and page render tests for vendor settings, checkout, pay/go, number, order pages and admin (pass). Still to do by a human: open every Stryve page with the dev server, confirm zero CSP violations in the console and no overflow at 375 px.

**T106 real Stryve E2E: BLOCKED** - needs Stryve's test environment and test credentials, which are not available. To pin once they exist: the "not found" answer of the probe, the cancel answer (and cancelling a paid invoice), the real return and callback signature with Stryve's actual field names (`stryve_reference` vs `stryve_invoice_id`), amount format, timestamp window, rate-limit scope, other invoice status values, and whether `send-for-signup` sends an SMS. Pin them in `internal/platform/stryve/http_client_test.go` and `signal_test.go`.

**T107** `docs/security/security-reviews/2026-11-29-stryve-branch.md`: no Critical/High; two Low items.

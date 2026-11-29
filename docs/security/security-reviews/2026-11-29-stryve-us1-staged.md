# Security review: Stryve US1 (supplier connection), staged changes

Date: 2026-11-29. Scope: feature 003, tasks T001-T044 (setup, foundation, user story 1).
Method: manual self-review of every changed file against `docs/security/security_constitution.md`
and the plan's security review (SEC-001...SEC-009), plus the tests named below. This replaces the
`/speckit-security-review-staged` slash command for this run (the executor has no slash commands).

Result: **no Critical or High finding open.** Two Medium and three Low findings, listed below.

## What was reviewed

secretbox and key loading, config validation, migrations 265-267, the Stryve client (signer, limiter,
breaker, fake), stryvegate, RBAC entries, the supplierpay domain, connection service, probe, vault,
Postgres repositories (tenant, jobs, admin), the identity `VerifyPassword`, the composition adapters,
request-path log redaction, the worker jobs, compose and env files, the vendor settings page, its
handlers and routes, and the tests.

## Checks and evidence

| Area | Finding | Evidence |
|---|---|---|
| Credential storage | Client ID, client secret and Secret Key are AES-256-GCM sealed, each with its own AAD `supplierpay.connection:<org>:<column>:<version>`; the cached token has its own AAD and key id. Plaintext lives only in memory during one call, and buffers are zeroed after use. A ciphertext does not open under another column, version or organization. | `secretbox_test.go`, `TestFirstConnectIsActiveNowAndStoredEncrypted`, `TestConnectionLifecycleAgainstPostgres` |
| Key handling | Keys come from a file in production (docker secret, mutually exclusive with the env value), parsed with errors that never echo key text; `Secrets` redacts under `%v`, `%+v`, `%#v` and slog; the plain env variable is cleared after the ring is built; a world-readable key file produces a warning. Compose files carry no key value. | `config/stryve_test.go`, `secretbox/load_test.go` |
| Probe fails closed | 403 "Invalid signature", rejected credentials, a `success:true` answer for an impossible reference, 5xx, timeout, HTML, 429 and a redirect all save nothing and return a typed error; only a JSON "not found" passes. The probe never signs an amount or creates an invoice. | `TestProbeFailsClosed`, `TestProbePassesOnANotFoundAnswer`, `TestProbeDoesNotSignAnAmountOrCreateAnInvoice` |
| Step-up (SEC-001) | Connect, replace and disconnect require the current password (and a TOTP code when MFA is on), checked before any call to Stryve; five failures in 15 minutes lock the form (counted from audit rows, so it holds across replicas); the account lockout of identity also applies. A replace is stored as a pending version with a 24 hour hold; new invoices keep using the current credentials; every change alerts all managers in-app and by email; an admin freeze blocks staging and promotion. | `TestSubmitRequiresTheCurrentPassword`, `...TOTP...`, `TestStepUpLocksAfter...`, `TestPromoteAppliesAReplacementOnlyAfterTheHold`, `TestPromoteSkipsASuspendedConnection`, `TestEveryChangeAlertsAllManagers...` |
| Identity | `VerifyPassword` uses the login hash and lockout, always spends bcrypt time, records no login, and answers unknown users like wrong passwords. | `service_password_test.go` |
| CSRF | Every POST route sits behind the global CSRF middleware; a missing or mismatched token is refused before the service runs. | `TestStryvePostsNeedACSRFToken` |
| Permissions | Every route needs `vendor.payment_integration.manage` (owner by default, not granted to starter roles); the organization comes from the session, never from the form; anonymous, wrong-grant and no-organization callers never reach the service. Routes do not exist when the deployment switch is off, and changes are refused when the runtime switch is off. | `TestStryveRoutesNeedThePermission`, `TestStryveRoutesDoNotExistWithoutTheService`, `TestStryveRefusesChangesWhileTheSwitchIsOff`, `TestEverySidebarItemIsRevealedAndGatedByTheSamePermission` |
| Leaks | The canary test drives every supplier page and action in both languages and scans page bodies and headers, redirects, audit rows, notifications, e-mails, slog output and the stored columns: no canary found. Forms are write-only (no `value=`, `autocomplete` set, secrets are password inputs), pages send `Cache-Control: no-store` and `Referrer-Policy: no-referrer`, redirects carry only fixed translated text, unexpected errors become a generic message and are logged by cause only. The Stryve client logs method, path, status, duration, connection id and our code only. | `TestStryveSettingsLeakNoSecret`, `TestStryveFormsAreWriteOnly`, `TestNoSecretReachesLogsOrErrors`, `TestEveryActionWritesOneAuditRowWithoutSecrets` |
| Outbound HTTP | Base URL from the environment only (https required outside dev), 10 second timeout, TLS 1.2+, redirects refused, 64 KB cap, JSON into fixed structs, success only when `success == true`, no host from user input. | `http_client_test.go` |
| Row-level security | All seven supplierpay tables have FORCE RLS and a policy; isolation tests prove a cross-tenant read returns zero rows, the supplier cannot read `buyer_numbers` or `lookup_attempts`, and writes for another tenant fail. The platform audit log is read under the tenant, which its own policy allows. `invoice_events` cannot be updated or deleted by the application role. | `isolation_test.go` |
| AsSystem | Used only in `postgres/jobs_repo.go` and `postgres/admin_repo.go` (each use commented). The composition adapters use it to list one organization's members and to write notifications, like the existing UI dispatcher. | grep of the module |
| Request logs (SEC-008) | The return-token path is redacted in the request log, the panic log, the error responder and the error tracker. | `log_redaction_test.go`, `logredact_test.go` |
| Supply chain | No new third-party dependency. | `go.mod` unchanged |

## Findings

| # | Severity | Finding | Decision |
|---|---|---|---|
| 1 | Medium | A supplier who is disconnected can reconnect (with a different Stryve account) with no 24 hour hold, because the hold applies to a replace of a live connection only. An attacker therefore needs the user's password (and TOTP) to disconnect and reconnect; with those the account is lost anyway, but the hold and alert window that SEC-001 intends is skipped. The alert e-mails still go out at once. | Accepted for now, tracked. Fix before go-live: treat a reconnect with a different client ID within 30 days of a disconnect as a pending replacement (needs a pending state on a disconnected connection). |
| 2 | Medium | The Stryve request limiter is held in memory per process. The server (buyer-initiated calls) and the worker (background calls) each hold their own, so together they can exceed Stryve's 60 requests a minute (research R4). The effect is a 429 and a pause, not a security exposure, but it can delay payments. | Open item. Share the budget through Redis before enabling Stryve in production. |
| 3 | Low | The step-up lock uses a sliding window of audit rows, so a lock ends 15 minutes after the first of the five failures, not the last. | Accepted. |
| 4 | Low | A user who is signed in but has no right to the page can still make the server answer a login redirect with `auth_notice=forbidden`; this is the repository's existing behaviour for every gated page. | No change. |
| 5 | Low | Cancel-pending and switch off/on need no step-up (they cannot divert money), so a stolen session can cancel a replacement the real owner staged. Every one of them alerts all managers. | Accepted as designed (ui-routes contract). |

## Not covered by this review

Stories US2 onward (accept hook, workers that call Stryve with stored credentials, pay/go/return pages,
checkout, admin, ERP field). They get their own checkpoints (T063 and T096). The signature format is now
confirmed by Stryve and pinned with Stryve's official vector; the probe's "not found" answer and the cancel
answer still need confirmation on Stryve's test environment (research R3, R18).

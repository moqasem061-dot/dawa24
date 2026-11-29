---
document_type: security-review
review_type: plan
assessment_date: 2026-11-29
codebase_analyzed: dawa24 — specs/003-stryve-supplier-payments
total_files_analyzed: 11
total_findings: 9
overall_risk: HIGH
critical_count: 0
high_count: 2
medium_count: 4
low_count: 2
informational_count: 1
owasp_categories: [A01, A02, A04, A05, A07, A09]
cwe_ids: [CWE-640, CWE-306, CWE-359, CWE-200, CWE-79, CWE-636, CWE-526, CWE-345, CWE-532]
asvs_requirements: [V2.2.1, V3.7.1, V6.4.1, V8.3.4, V5.3.3, V7.1.1, V1.4.1]
mitre_techniques: [T1078, T1565.003, T1552.001]
field_summaries:
  document_type: "Always 'security-review'. Allows indexers to skip non-review documents."
  review_type: "Which command generated this document: audit, branch, staged, plan, tasks, followup, or export."
  assessment_date: "ISO 8601 date the review was performed (YYYY-MM-DD)."
  overall_risk: "Highest severity tier with active findings (CRITICAL, HIGH, MEDIUM, LOW, INFORMATIONAL), or NONE when no active findings exist."
  critical_count: "Number of Critical findings (CVSS 9.0-10.0)."
  high_count: "Number of High findings (CVSS 7.0-8.9)."
  medium_count: "Number of Medium findings (CVSS 4.0-6.9)."
  low_count: "Number of Low findings (CVSS 0.1-3.9)."
  informational_count: "Number of Informational findings."
  owasp_categories: "OWASP Top 10 2025 categories (A01-A10) that have at least one finding."
  cwe_ids: "CWE identifiers referenced in this document."
  asvs_requirements: "ASVS v4.0 requirements mapped to findings."
  mitre_techniques: "MITRE ATT&CK techniques applicable to findings."
  finding_id: "Unique finding identifier (SEC-NNN) for cross-referencing and task linkage."
  location: "Artifact or code path and line number supporting the finding (path/to/artifact:line)."
  owasp_category: "OWASP Top 10 2025 category for this finding (AXX:2025-Name)."
  cwe: "Common Weakness Enumeration identifier with short name (CWE-NNN: Name)."
  cvss_score: "CVSS v3.1 base score (0.0-10.0). 9.0+=Critical, 7.0-8.9=High, 4.0-6.9=Medium, 0.1-3.9=Low."
  security_task: "Security task ID for backlog tracking and remediation follow-up (TASK-SEC-NNN). Supports legacy spec_kit_task as alias."
---

# Security Review — Plan: Pay Suppliers With Stryve (003)

## Executive summary

The plan is strong on the classic web risks: no CSP loosening, server-side-only calls to
an env-fixed host (no SSRF), authenticated encryption of credentials with row binding,
opaque return tokens, "paid only from Stryve's answer", one invoice per shipment, RLS and
audit everywhere. The main gap is **business-logic fraud**: changing a supplier's Stryve
credentials is effectively changing *where buyers' money goes*, and the plan treats it as
an ordinary settings edit. Two HIGH findings follow from that and from the buyer-phone
data flow being visible to the wrong side. No critical issues; none block planning, but
the HIGH items must be folded into the plan before `/speckit-tasks`.

## Plan artifacts reviewed

spec.md, plan.md, research.md, data-model.md, contracts/ui-routes.md,
contracts/erp-api.md, contracts/stryve-outbound.md, quickstart.md,
checklists/requirements.md, .specify/memory/constitution.md, AGENTS.md;
prior audit docs/security/security-reviews/2026-09-16-full-audit.md (SEC-001 RLS bypass
by superuser revalidated: the Hostinger stack runs the app as `dawa24_app`
NOBYPASSRLS, so this plan's RLS reliance holds — keep it that way).

## Findings

### SEC-001 (HIGH) — Payout-destination change has no step-up, cooling-off or alert
- **Type**: design gap / missing control
- **Location**: contracts/ui-routes.md (POST /vendor/settings/payments/stryve), spec.md US1
- **OWASP**: A07:2025-Authentication Failures · **CWE**: CWE-640 / CWE-306 · **ASVS**: V2.2.1, V3.7.1
- **CVSS**: 7.6 · **MITRE**: T1078 (valid accounts), T1565.003
- **Issue**: Anyone holding a supplier owner/admin session (phished, shared laptop,
  ex-employee) can replace the Stryve credentials with another Stryve account. From the
  next acceptance on, every buyer pays the attacker. Nothing re-authenticates, delays or
  alerts.
- **Fix**: (1) Re-authenticate (password, plus TOTP when enabled) on connect, replace and
  disconnect. (2) A **24-hour hold** after a *replace*: new invoices keep using the old
  credentials (or wait) until the hold ends; owners can cancel the change during it.
  (3) Notify **all** supplier owners/admins in-app and by email immediately, and show an
  admin alert. (4) Show on the connection card "Stryve account changed on … by …".
  (5) Admin can freeze a connection. First-time connect needs no hold.
- **Task**: TASK-SEC-001

### SEC-002 (HIGH) — Buyer's Stryve mobile number readable by the supplier side
- **Type**: verified design flaw
- **Location**: data-model.md (`supplierpay.invoices.mobile_number`; RLS "supplier OR buyer")
- **OWASP**: A01:2025-Broken Access Control · **CWE**: CWE-359 · **ASVS**: V8.3.4
- **CVSS**: 7.1
- **Issue**: RLS is row-level. The invoice row is visible to the supplier, so the buyer's
  personal phone (possibly the pharmacist's private number) is readable by any supplier
  query, export or future screen. This contradicts "never exposed to suppliers".
- **Fix**: Do not store the number on the invoice. Keep it only in
  `supplierpay.buyer_numbers` (buyer-only RLS) and pass it to Stryve at call time. Supplier
  views use an explicit column list. Add a test that supplier-side reads never return it.
- **Task**: TASK-SEC-002

### SEC-003 (MEDIUM) — Phone numbers sent to Stryve before the buyer asks to pay
- **Type**: unsafe assumption (privacy / minimisation)
- **Location**: research.md R10, spec.md US3
- **OWASP**: A04:2025-Insecure Design · **CWE**: CWE-359 · **CVSS**: 5.3
- **Issue**: Auto-lookup sends the branch phone and then the user's personal phone to
  Stryve under the supplier's identity. If it runs at acceptance time, numbers leave
  Dawa24 before the buyer acted, and a personal number is shared just to test it.
- **Fix**: Run lookups only when the buyer presses "Pay with Stryve". Show a one-line
  notice at checkout ("Your branch/user phone may be checked with Stryve"). Validate
  Egyptian mobile format before any call. Keep rate limits.
- **Task**: TASK-SEC-003

### SEC-004 (MEDIUM) — Connection test fails open on unexpected answers
- **Type**: unsafe assumption
- **Location**: research.md R3 ("any other answer passes it")
- **OWASP**: A05:2025-Security Misconfiguration · **CWE**: CWE-636 · **CVSS**: 4.3
- **Issue**: A 500, timeout or HTML error page would "pass", saving credentials whose
  signing key was never proven; the first real invoice then fails for buyers.
- **Fix**: Pass only on a recognised "invoice not found" style answer (status and JSON
  shape agreed with Stryve). 5xx, timeouts or unknown shapes = "Couldn't verify, try
  later", nothing saved.
- **Task**: TASK-SEC-004

### SEC-005 (MEDIUM) — Encryption key exposure through the container environment
- **Type**: missing control (deployment hardening)
- **Location**: research.md R2, plan.md (env `SECRETS_ENCRYPTION_KEYS`)
- **OWASP**: A02:2025-Cryptographic Failures · **CWE**: CWE-526 · **CVSS**: 5.5 · **MITRE**: T1552.001
- **Issue**: Env vars appear in `docker inspect`, `/proc/<pid>/environ` and crash dumps,
  and sit in the same `.env` as the database password, so one leak of `.env` plus a DB dump
  decrypts everything.
- **Fix**: Support reading keys from a file (`SECRETS_ENCRYPTION_KEYS_FILE`, docker
  secret, mode 0400) and prefer it in production; keep the key out of `.env` backups;
  clear the env var after reading; never log config. Document in
  SECURITY_DATABASE_AND_SECRETS.md.
- **Task**: TASK-SEC-005

### SEC-006 (MEDIUM) — Adopting an existing Stryve invoice by reference on retry
- **Type**: design gap
- **Location**: research.md R8 ("look up by supplier_reference before creating again")
- **OWASP**: A04:2025-Insecure Design · **CWE**: CWE-345 · **CVSS**: 4.9
- **Issue**: `D24-<shipment_number>` is guessable. An invoice someone created at Stryve
  with that reference (wrong amount) could be adopted, and Stryve's status answer has no
  amount to catch it.
- **Fix**: Make the reference unguessable and ours: `D24-<shipment_number>-<8 random
  base32>`, generated in the acceptance transaction. Adopt a found invoice only if its
  reference equals the stored one exactly and a create attempt timed out; otherwise alert.
- **Task**: TASK-SEC-006

### SEC-007 (LOW) — Unsafe embedding of the Stryve URL in the /go page script
- **Type**: missing control
- **Location**: research.md R5, contracts/ui-routes.md (GET …/stryve/go)
- **OWASP**: A05:2025 (Injection family) · **CWE**: CWE-79 · **ASVS**: V5.3.3 · **CVSS**: 3.5
- **Issue**: The URL is validated by host, but if it is string-concatenated into the
  nonce'd script, a crafted path/query from Stryve could break out of the string.
- **Fix**: Pass the URL via a `data-` attribute or `templ.JSONScript`; the script reads
  it and calls `location.assign`. Re-parse with `net/url` and allow only `https` +
  allowlisted host; drop fragments.
- **Task**: TASK-SEC-007

### SEC-008 (LOW) — Return token in URL path ends up in logs
- **Type**: missing control
- **Location**: research.md R6
- **OWASP**: A09:2025-Logging & Alerting Failures · **CWE**: CWE-532 · **CVSS**: 2.6
- **Issue**: Access logs and browser history keep the return token. Impact is low (it only
  triggers a check), but it is a bearer value.
- **Fix**: Redact `/payments/stryve/return/*` paths in request logging; make tokens
  single-use for state-changing effects (a check) with a short reuse window; no-referrer.
- **Task**: TASK-SEC-008

### SEC-009 (INFORMATIONAL) — Stryve `success:false` with HTTP 200
- **Location**: contracts/stryve-outbound.md
- **Note**: Treat `success != true` as failure regardless of status code; never trust
  only the HTTP status. Map to `unexpected_response`.

## Confirmed secure patterns

- Base URL from env only, https, no redirects followed, capped bodies, timeouts, breaker
  (SSRF and token-leak resistant).
- No CSP change; POST+CSRF → 303 local → top-level navigation; no iframe.
- Paid state only from `check-status` for our invoice ID; forged/foreign return tokens
  indistinguishable.
- AES-256-GCM with AAD bound to org + column + version; key ids for rotation; write-only
  forms; masked hint; canary leak test across outputs.
- Exactly-once invoice via partial unique index + unique job; acceptance never waits on
  Stryve.
- RLS + explicit org filters + isolation tests; RBAC route guard; WriteAudit on all
  changes; admins can never reveal secrets.

## Architecture Guard

Not installed in this repository; skipped. Module boundaries were checked manually: the
plan respects AGENTS.md rule 5 (ports in `cmd/server`, platform imports no module).

## Action Plan & Next Steps

1. **Before /speckit-tasks**: fold SEC-001 to SEC-006 into the plan and data model
   (re-auth + 24 h hold + alerts; drop `invoices.mobile_number`; lookup at pay time with
   notice; strict connection-test pass rule; key file support; random reference suffix).
2. SEC-007 and SEC-008 become implementation tasks with tests.
3. **Durable memory**: suggest capturing "payout-destination changes need step-up +
   hold + alerts" as a project security decision — only with the owner's approval.
4. No critical findings; `/security-review-followup` is optional since the fixes are
   design edits.

```text
| docs/security/security-reviews/2026-11-29-stryve-plan.md | plan | 2026-11-29 | HIGH | C:0 H:2 M:4 L:2 | A01,A02,A04,A05,A07,A09 |
```

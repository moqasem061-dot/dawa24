---
document_type: security-review
review_type: tasks
assessment_date: 2026-11-29
codebase_analyzed: dawa24 — specs/003-stryve-supplier-payments/tasks.md
total_files_analyzed: 10
total_findings: 5
overall_risk: MEDIUM
critical_count: 0
high_count: 0
medium_count: 2
low_count: 2
informational_count: 1
owasp_categories: [A01, A04, A09]
cwe_ids: [CWE-639, CWE-352, CWE-778, CWE-799]
asvs_requirements: [V4.2.1, V4.2.2, V7.1.3, V11.1.4]
mitre_techniques: []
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
  asvs_requirements: "Verified ASVS requirements mapped to findings."
  mitre_techniques: "Verified MITRE ATT&CK techniques applicable to findings."
  finding_id: "Unique finding identifier (SEC-NNN) for cross-referencing and task linkage."
  location: "Artifact or code path and line number supporting the finding (path/to/artifact:line)."
  owasp_category: "OWASP Top 10 2025 category for this finding (AXX:2025-Name)."
  cwe: "Common Weakness Enumeration identifier with short name (CWE-NNN: Name)."
  cvss_score: "CVSS v3.1 base score (0.0-10.0). 9.0+=Critical, 7.0-8.9=High, 4.0-6.9=Medium, 0.1-3.9=Low."
  security_task: "Security task ID for backlog tracking and remediation follow-up (TASK-SEC-NNN). Supports legacy spec_kit_task as alias."
---

# Security Review — Tasks: Pay Suppliers With Stryve (003)

## Executive summary

The task list converts the plan faithfully: secure foundations (config fail-fast,
secretbox, RLS migrations with isolation tests, the hardened Stryve client) all come in
Phase 2 before any story; every risky story starts with failing tests; all nine plan
findings (2026-11-29-stryve-plan.md SEC-001…009) map to concrete tasks. No High or
Critical gaps. Two Medium gaps: cross-organization access (IDOR) and CSRF are tested on
the supplier settings only, not on the buyer, supplier-order and admin actions; and the
only security checkpoint for this money-moving feature is at the very end.

## Tasks reviewed

tasks.md (T001–T093) against plan.md (rev. 2), spec.md (FR-001…051), research.md
(R1–R17), data-model.md, contracts/*, quickstart.md, AGENTS.md, constitution, and the
plan review docs/security/security-reviews/2026-11-29-stryve-plan.md.

Plan-review traceability (revalidated, all OPEN→COVERED in tasks):
SEC-001 → T029, T034, T039, T040, T042; SEC-002 → T009, T027, T062, T064;
SEC-003 → T056, T061, T063; SEC-004 → T034, T038; SEC-005 → T001, T004, T008;
SEC-006 → T025, T047, T053; SEC-007 → T049, T057; SEC-008 → T032;
SEC-009 → T017, T020.

## Findings

### SEC-T01 (MEDIUM) — Missing coverage: IDOR and CSRF tests for buyer, order and admin actions
- **Location**: tasks.md T035 (vendor settings only), T048, T057, T071, T076, T079
- **OWASP**: A01:2025-Broken Access Control · **CWE**: CWE-639, CWE-352 · **ASVS**: V4.2.1, V4.2.2 · **CVSS**: 6.5
- **Issue**: Ownership checks are described in implementation tasks, but no test proves
  that buyer org B cannot press Pay/Go/Check/"refund not received" on buyer org A's
  shipment, that supplier B cannot "mark refunded" or "check now" on supplier A's
  invoice, or that non-admins get 403 on admin Stryve routes. CSRF is asserted only on
  vendor settings. These are the endpoints that move people toward payments.
- **Fix**: Add a test task in Phase 4 (before T051): an access matrix test over every
  Stryve route × {owner org, other buyer org, other supplier org, admin, anonymous},
  asserting 404/403 and no state change, plus a missing-CSRF-token 403 for every POST, and
  that supplier-side responses never include `redirect_url`/return tokens. Extend it in
  US4–US6.
- **Task**: TASK-SEC-T01

### SEC-T02 (MEDIUM) — Unsafe sequencing: no security checkpoint before the payment flow is built on top
- **Location**: tasks.md Phase 3/4 checkpoints; T093 is the only review
- **OWASP**: A04:2025-Insecure Design · **CWE**: CWE-1053 (missing documentation of design) → tracked as process gap · **CVSS**: 4.0
- **Issue**: Credential handling (US1) and payment truth (US2) are the two highest-risk
  slices. A flaw found only at T093 would force rework across later stories.
- **Fix**: Add a task at the end of US1 and at the end of US2: run
  `/speckit-security-review-staged` (or `-branch`) on the changes so far and resolve
  High/Critical before continuing.
- **Task**: TASK-SEC-T02

### SEC-T03 (LOW) — Unverifiable acceptance: supplier connection actions' audit entries not tested
- **Location**: tasks.md T034, T039
- **OWASP**: A09:2025-Security Logging & Alerting Failures · **CWE**: CWE-778 · **ASVS**: V7.1.3 · **CVSS**: 3.1
- **Issue**: T039 writes audit entries but T034 does not assert them (admin audit is
  tested in T077, invoice events nowhere explicitly).
- **Fix**: T034 asserts an audit row (actor, org, action, outcome, no secrets) for
  connect, replace, cancel, promote, toggle, disconnect; T054/T072 assert invoice audit
  rows for paid/cancelled/refund transitions.
- **Task**: TASK-SEC-T03

### SEC-T04 (LOW) — Missing abuse tests for manual re-check cooldowns
- **Location**: tasks.md T054, T071 (cooldown implemented, not tested)
- **OWASP**: A04:2025-Insecure Design · **CWE**: CWE-799 · **ASVS**: V11.1.4 · **CVSS**: 3.1
- **Issue**: Repeated "Check now" by buyer/supplier/admin could burn the supplier's
  Stryve quota (60/min) and starve real payments if the cooldown or buyer reserve
  regresses.
- **Fix**: Add assertions to T046: 20 rapid manual checks → one Stryve call per 60 s per
  invoice; background job never consumes the 15/min buyer reserve.
- **Task**: TASK-SEC-T04

### SEC-T05 (INFORMATIONAL) — Undefined: connection changed between checkout and acceptance
- **Location**: tasks.md T051/T052; spec FR-010, FR-033, FR-034
- **Note**: If a supplier switches Stryve off, is suspended, or disconnects after a
  Stryve order is placed but before it accepts, T051 does not say what happens. Suggested
  rule: switched off or suspended → still create the invoice with the current credentials
  (the buyer already chose Stryve; "off" only affects new orders); disconnected → the
  supplier must reconnect or the buyer is offered to switch the shipment to another
  method; the supplier is warned at accept time. Record the decision in T051.

## Confirmed secure patterns

- Secure foundations first: config fail-fast (T001), secretbox with tests first
  (T006–T008), RLS + isolation tests (T009, T012), hardened client with contract tests
  (T015–T020), all before any story.
- Tests precede implementation in every story; negative tests exist for probe
  fail-closed, forged returns, redirect hosts, concurrency, Stryve outages, buyer-number
  privacy, payout-change step-up and hold, log redaction.
- Canary leak test introduced in US1 and extended through Polish (T036, T060, T089).
- Parallel markers never run a story before Phase 2; T056 → T083 ordering is called out.
- Do-not list (research R17) is referenced at the top of tasks.md.

## Architecture Guard

Not installed in this repository; skipped. Module-boundary rules are covered by the
plan's executor guide and `go test ./test/ -run Boundaries` in T091.

## Resolution (applied 2026-11-29)

Task IDs above refer to the original numbering (T001–T093). tasks.md was renumbered to
T001–T096 after these fixes:

| Finding | Applied in tasks.md (new IDs) |
|---|---|
| SEC-T01 | New T052 access matrix test (stryve_access_matrix_test.go); extended by T074, T079, T082 |
| SEC-T02 | New T045 (after US1) and T063 (after US2) security checkpoints; phase checkpoints gate on them |
| SEC-T03 | Audit assertions added to T034, T047 (paid) and T075 (cancel/refund/dispute) |
| SEC-T04 | Cooldown and buyer-reserve assertions added to T047 |
| SEC-T05 | Decision recorded in T053; new `needs_connection` state in data-model.md |

## Action Plan & Next Steps

1. Apply SEC-T01…T04 as task edits (one new test task in US2, two checkpoint tasks, and
   assertion additions) and record the SEC-T05 decision in T051 — before implementation.
2. No High/Critical findings: `/security-review-followup` is not required.
3. Durable memory: no new durable lesson beyond the plan review's suggestion (payout
   changes need step-up + hold + alerts); capture only with the owner's approval.

```text
| docs/security/security-reviews/2026-11-29-stryve-tasks.md | tasks | 2026-11-29 | MEDIUM | C:0 H:0 M:2 L:2 | A01,A04,A09 |
```

---
document_type: security-review
review_type: staged
assessment_date: 2026-11-29
codebase_analyzed: F:/dawa24
total_files_analyzed: 168
total_findings: 0
overall_risk: NONE
critical_count: 0
high_count: 0
medium_count: 0
low_count: 0
informational_count: 0
owasp_categories: []
cwe_ids: []
asvs_requirements: [V4.1.1, V4.2.1, V5.1.1, V8.3.1, V10.3.1]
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
  asvs_requirements: "ASVS v4.0 requirements mapped to findings."
  mitre_techniques: "MITRE ATT&CK techniques applicable to findings."
  finding_id: "Unique finding identifier (SEC-NNN) for cross-referencing and task linkage."
  location: "Artifact or code path and line number supporting the finding (path/to/artifact:line)."
  owasp_category: "OWASP Top 10 2025 category for this finding (AXX:2025-Name)."
  cwe: "Common Weakness Enumeration identifier with short name (CWE-NNN: Name)."
  cvss_score: "CVSS v3.1 base score (0.0-10.0). 9.0+=Critical, 7.0-8.9=High, 4.0-6.9=Medium, 0.1-3.9=Low."
  security_task: "Security task ID for backlog tracking and remediation follow-up (TASK-SEC-NNN). Supports legacy spec_kit_task as alias."
---

# Security review — Stryve US2

Reviewed 2026-11-29 against the security constitution and the plan/task reviews. No open High/Critical finding was identified in the implemented US2 surfaces. This is a manual code review with regression evidence, not a penetration test or authorization to enable the unfinished feature.

## Scope and method

Used a temporary Git index (`F:/gotmp/stryve-us2-review.index`) initialized from HEAD and staged the changed cmd/internal/migration paths there. The user's normal index remains unchanged. The checked-in security-review extension lacks an installed binary; a Node alias called its actual `getGitDiffSummary({staged:true})` implementation. Its JSON returned `isStaged: true`, 168 files. Inspected `git diff --cached` from that index; no unstaged fallback. The snapshot includes the US1 dependency changes; new analysis focuses on acceptance, invoice workers, checkout, buyer pay/go/return and shipment fallback. Generated templates are included. No new dependency was added. The optional memory artifacts were absent except the existing security-review index; no durable memory was written.

## Verified boundaries

- Buyer routes require capabilities, signed actor identity, invoice UUID plus buyer organization, and bound branch. Method forms cannot choose buyer, wallet owner or amount. Return tokens are random, hashed, owned and consumed once; foreign/random/replayed tokens render the same neutral page. A return only triggers a provider status check.
- Paid requires the provider client's success validation, matching remote invoice ID and paid status. The database cooldown covers manual/job/return calls; Redis shares the 60/minute global/per-connection budget and reserves 15 for buyers. Background work uses background priority.
- No provider call occurs in a database transaction. Acceptance snapshots exact shipment money and stores the encrypted return token in its durable unique job, with invoice-specific associated data. Reference adoption requires a recorded timeout, exact nonempty reference and a validated nonempty redirect. Missing fields fail closed and alert.
- Redirects require HTTPS, exact allowlisted host and no userinfo/fragment. The hop uses an escaped data attribute and a nonce script, no-referrer and no-store. There is no browser provider API call or CSP expansion.
- Supplier projections omit buyer payment links and tokens. The real credential canary includes actual acceptance/create plus buyer checkout/order/pay/go pages, notices, mail, audit and logs. Return paths are redacted centrally.
- Shipment replacement locks parent order before invoice and shipments, rechecks needs_connection/no remote invoice, locks the enabled method row, and atomically cancels only the local invoice. Existing wallet idempotency and refund accounting apply. Manual receipts and delivery collection cannot overwrite the whole Stryve aggregate or settle another supplier's shipment.
- Tenant SQL uses transaction helpers; privileged worker/replacement operations remain centralized in jobs_repo.go with explicit target scoping. Module boundaries remain intact.

## Evidence and limitations

Fresh database `dawa24_stryve_override_test` at localhost:15439 migrated successfully through269 and tests ran as restricted dawa24_app. Provider fake tests, supplierpay Postgres tests, buyer UI/access/CSRF/canary tests, root website/ERP concurrent acceptance and mixed-method settlement tests passed. Commerce delivery/wallet selections and repository boundary/CSP/markup/isolation gates passed. A full build passed. Vet is tracked in quickstart results.

The old disposable database refused the current265 checksum. It was not repaired or modified; a fresh disposable database was used. Migration269 has now been applied and must remain immutable.

US3 number gating, US4 supplier/ERP views, US5 provider cancellation/refunds, US6 admin and US8 authenticated signals/amount-review are not implemented yet and are outside this checkpoint. Runtime activation must wait for the full feature/go-live checks. The previously documented US1 Low accepted design risks remain in that report. Both US1 Medium follow-ups (reconnect hold and shared limiter) are implemented and regression tested.

## Action plan

Continue US3, extend the route matrix with each new surface, then complete the later story checks and final review before activation.

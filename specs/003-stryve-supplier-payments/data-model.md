# Data Model: Pay Suppliers With Stryve

Schema `supplierpay` (new). Every tenant-owned table: `ENABLE` + `FORCE ROW LEVEL
SECURITY`, policy via `platform.tenant_visible(...)`, a cross-tenant isolation test, Arabic
column comments. Money is `NUMERIC(14,2)` ↔ `money.Amount`. Migration numbers start at
265 (expand-only).

## supplierpay.connections — one per supplier organization

| Column | Type | Notes |
|---|---|---|
| id | BIGINT identity PK | |
| organization_id | BIGINT NOT NULL UNIQUE → org.organizations | the supplier; RLS key |
| provider | TEXT NOT NULL CHECK = 'stryve' | room for another provider later |
| status | TEXT NOT NULL | `active`, `off` (supplier switched off), `disconnected` |
| admin_suspended_at | TIMESTAMPTZ NULL | set only by platform admin |
| admin_suspension_reason | JSONB NULL | `{ar,en}` shown to the supplier |
| client_id_hint | TEXT NOT NULL | last 4 characters of the current client ID |
| connected_by | BIGINT NOT NULL → identity.users | |
| connected_at, updated_at | TIMESTAMPTZ | |
| last_ok_at, last_error_at | TIMESTAMPTZ NULL | |
| last_error_code | TEXT NULL | our error code, never Stryve's raw body |
| credentials_version | INT NOT NULL DEFAULT 1 | version of the *current* credentials |
| pending_version | INT NULL | a replace waiting out its 24 h hold (research R16) |
| pending_effective_at | TIMESTAMPTZ NULL | when the pending version becomes current |
| pending_by | BIGINT NULL → identity.users | who requested the replace |

Rules:
- Usable for **new** invoices only when `status='active' AND admin_suspended_at IS NULL`
  and the platform switch is on.
- A replace stores the new credentials as a `credential_versions` row (below) with
  `state='pending'` and sets `pending_*`. A job promotes it at `pending_effective_at`
  (current → `retired`, pending → `current`). Cancelling deletes the pending row.
- Retired versions are kept while any non-final invoice references them; then destroyed.
- Step-up and the hold are enforced in the service, not only the UI.
- A reconnect stages pending credentials and keeps `status='disconnected'` through
  the 24-hour hold; promotion activates it. Purging never removes pending credentials.
- `disconnected` deletes every credential version when no open invoice references the
  connection; otherwise disconnect is refused (UI offers cancel-unpaid-first).
- AAD for every ciphertext: `supplierpay.connection:<organization_id>:<column>:<credentials_version>`.

## supplierpay.credential_versions

| id | connection_id → connections | organization_id | version | state (`pending`,`current`,`retired`) | client_id_enc, client_secret_enc, signing_key_enc, token_enc, token_expires_at, key_id | client_id_hint | created_by | created_at | retired_at |

UNIQUE (connection_id, version); at most one `current` and one `pending` per connection
(partial unique indexes). The encrypted columns live **only here**, not on
`connections` (so the connection row the UI reads never contains ciphertext). RLS on
`organization_id`. Retired rows are deleted by a job once no non-final invoice uses that
version.

## supplierpay.invoices — one per Stryve-paid shipment

| Column | Type | Notes |
|---|---|---|
| id | BIGINT identity PK | |
| public_id | UUID NOT NULL UNIQUE | used in URLs/UI, never the numeric id |
| supplier_org_id | BIGINT NOT NULL | the shipment's organization |
| buyer_org_id | BIGINT NOT NULL | the order's organization |
| buyer_branch_id | BIGINT NOT NULL | |
| order_id, shipment_id | BIGINT NOT NULL → commerce | |
| connection_id | BIGINT NOT NULL → connections | |
| credentials_version | INT NULL | which credentials created it; NULL only while status = `needs_connection` (CHECK) |
| supplier_reference | TEXT NOT NULL | `D24-<shipment_number>-<8 random base32>`; UNIQUE per connection; never changes |
| create_timed_out_at | TIMESTAMPTZ NULL | set when a create call timed out (allows adoption, research R8) |
| stryve_invoice_id | TEXT NULL | set after create succeeds |
| redirect_url | TEXT NULL | validated host before every use |
| amount | NUMERIC(14,2) NOT NULL CHECK > 0 | shipment total at acceptance |
| currency | TEXT NOT NULL DEFAULT 'EGP' | |
| status | TEXT NOT NULL | see state machine |
| return_token_hash | BYTEA NOT NULL UNIQUE | SHA-256 of the return token |
| create_attempts | INT NOT NULL DEFAULT 0 | |
| next_check_at | TIMESTAMPTZ NULL | NULL = not scheduled |
| last_checked_at, paid_at, cancelled_at | TIMESTAMPTZ NULL | |
| cancel_requested_at | TIMESTAMPTZ NULL | set when the shipment is cancelled/rejected/failed; Pay is hidden from then on; `cancelled` only after Stryve confirms (contracts/stryve-outbound.md, Cancel) |
| cancel_attempts | INT NOT NULL DEFAULT 0 | admin alert after 5 |
| created_at, updated_at | TIMESTAMPTZ | |

Indexes: partial UNIQUE (shipment_id) WHERE status <> 'cancelled'; (next_check_at) WHERE
status='awaiting_payment'; (supplier_org_id, created_at); (buyer_org_id, created_at).

RLS: visible when `tenant_visible(supplier_org_id) OR tenant_visible(buyer_org_id)`.
Writes from the UI are filtered by the acting side explicitly in SQL as well. The invoice
row holds **no personal data** (no mobile number; SEC-002). `redirect_url` and
`return_token_hash` are selected only by buyer-side and job queries; supplier queries use
an explicit column list without them.

Owner decision (2026-11-29): the durable create job carries `return_token_key_id`
and `return_token_enc`, encrypted with secretbox and AAD
`supplierpay.invoice:<supplier_org_id>:<invoice_id>:return_token`. The invoice still
stores only the hash. Job uniqueness uses invoice ID alone; retries use the same token.
Keep old encryption keys available while queued or retryable create jobs reference them.

### Invoice state machine

```
preparing ──create ok──▶ awaiting_payment ──check: paid──▶ paid
    │                         │                              │
    │ shipment cancelled      │ shipment cancelled            │ shipment cancelled /
    ▼                         ▼ (Stryve cancel ok)            ▼ rejected / returned
 cancelled                cancelled                       refund_due ──supplier marks──▶ refunded
                              │ Stryve says paid while cancelling
                              └──────────────▶ paid ──▶ refund_due

needs_connection ──supplier reconnects──▶ preparing
    │ shipment cancelled / buyer switches the shipment to another method
    ▼
 cancelled
```
- `needs_connection` (SEC-T05): the shipment was accepted for a Stryve order but the
  supplier has no current credentials (disconnected after checkout). No Stryve call is
  made. The supplier is warned on the accept screen; the buyer may switch that shipment to
  another enabled method (invoice → `cancelled`). Switched off or admin-suspended
  suppliers do **not** use this state: their invoice is created normally, because "off"
  only blocks new checkouts.
- `preparing` retries creation with backoff (1, 5, 15, 60 min, then hourly; alert
  supplier+admin after 5 failures). Before each retry, look up by supplier_reference to
  avoid a duplicate at Stryve.
- `paid` is set only from a `check-status` answer for our `stryve_invoice_id`.
- `awaiting_payment → cancelled` needs a cancel answer with `success == true` **and** a
  follow-up check-status that no longer says `pending`; until then the row keeps
  `cancel_requested_at` set and keeps being re-checked (a `paid` answer still wins → paid
  → refund_due).
- Final states: `cancelled`, `refunded`. Every transition writes `invoice_events` and an
  audit entry.

## supplierpay.invoice_events (append-only history)

| id | invoice_id | from_status | to_status | source (`accept`,`job`,`return`,`buyer`,`supplier`,`admin`,`erp`) | actor_user_id NULL | note JSONB NULL | created_at |

No Stryve response bodies stored; only our codes.

## supplierpay.refunds

| id | invoice_id UNIQUE | amount NUMERIC(14,2) | reason (`cancelled`,`rejected`,`returned`) | status (`due`,`refunded`,`disputed`) | marked_by, marked_at, reference TEXT ≤100 | buyer_reported_at | created_at |

## supplierpay.buyer_numbers — one per buyer branch

| buyer_org_id | buyer_branch_id UNIQUE | mobile_number TEXT (normalised `01XXXXXXXXX`) | source (`remembered`,`branch`,`user`,`typed`) | confirmed_at | updated_by |

Visible only to the buyer organization (and admins). Never exposed to suppliers.

## supplierpay.lookup_attempts (rate limiting / abuse audit)

| buyer_org_id | buyer_branch_id | number_suffix (last 3) | kind (`auto`,`typed`) | created_at |

Kept 30 days.

## Changes to existing tables

### Migration 269 — per-shipment payment overrides (owner approved)

- `commerce.order_shipments.payment_method_override TEXT NULL` references an enabled
  billing method selected when cancelling a `needs_connection` invoice. The parent
  order keeps `payment_method='stryve'`; other shipments retain their original method.
- `manual_paid_at TIMESTAMPTZ NULL` records settlement from the issuing supplier's
  billing invoice. Wallet alternatives reuse the existing per-shipment wallet ledger
  and paid/refunded amounts. COD can also settle through recorded delivery collection.
- The invoice-version CHECK permits a cancelled invoice without credentials only
  when no remote Stryve invoice exists. The previous CHECK prevented cancelling
  `needs_connection` invoices, including disconnect-with-cancel.
- All changes inherit the existing table RLS. A method switch locks the order before
  the invoice/shipment, validates the billing row, debits a wallet if selected, cancels
  the uncreated Stryve invoice, and writes history/audit in one transaction.

### Migrations 266–267 — method configuration and runtime flag

- `billing.platform_payment_methods`: add `kind TEXT NOT NULL DEFAULT 'manual' CHECK
  (kind IN ('manual','integrated'))`, `archived_at TIMESTAMPTZ NULL`, CHECK on
  `provider_type`; seed integrated rows `wallet`, `cod` (update kind) and `stryve`
  (`is_checkout_enabled=false` until an admin enables it).
- `platform_admin.feature_flags`: seed `stryve.enabled = false`.
## Added by migration 268_supplierpay_signals (User Story 8, research R19)

Added in a **new** migration (265 may already be applied locally; never edit it).
- `supplierpay.connections`: `callback_token_hash BYTEA NULL UNIQUE` (SHA-256 of a 256-bit
  random token), `callback_token_created_at TIMESTAMPTZ NULL`, `callback_token_created_by
  BIGINT NULL → identity.users`. Replace = overwrite hash; clear = set NULL.
- `supplierpay.invoices`: `amount_review BOOLEAN NOT NULL DEFAULT false` (set when a valid
  signal's amount differs; while true, check-status cannot set paid; only an admin clears
  it, audited), `last_signal_at TIMESTAMPTZ NULL`.
- `supplierpay.callback_receipts` (append-only, kept 90 days): `id`, `connection_id NULL`
  (NULL when token unknown), `organization_id NULL`, `kind` (`callback`,`return`),
  `signature_ok BOOL`, `invoice_id NULL`, `outcome` (`checked`,`bad_signature`,
  `weak_fields`,`unknown_reference`,`amount_mismatch`,`unknown_token`,`rate_limited`),
  `source_ip_hash BYTEA NULL`, `created_at`. **No raw body, query string, signature or
  amount text.** RLS: `tenant_visible(organization_id)` for supplier reads; NULL-org rows
  admin-only via the admin repository. Isolation test required.
- The callback lookup by token hash runs with `database.AsSystem` in the webhook
  repository only (no tenant is known before the token resolves); every query after that
  is scoped to the resolved connection's organization.

- `commerce.orders.payment_method`: unchanged column; value `stryve` for Stryve orders.
  Order `payment_status` is derived for Stryve orders: all non-cancelled shipments paid →
  `paid`, some → `partially_paid`, refunds due/refunded → `partially_refunded`/`refunded`.
- RBAC: vendor capability `vendor.payment_integration.manage` (owner/admin roles by
  default); admin permission `platform.payment.stryve.manage`.

## Added by migration 270_erp_payment_change_marker

`erp.order_imports.payment_changed_at TIMESTAMPTZ NULL` retains acknowledgement history. Invoice status transitions update the existing sales acknowledgement for that supplier/shipment and purchase acknowledgements for the buyer/order through the ERP port. An acknowledgement is `changed` while the marker is newer than `acked_at`; reacknowledging the same reference clears the condition. No new table or RLS bypass is added.

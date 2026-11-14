# Module: Compare (The AI Compare & Discount Engine)

## Overview

The `compare` bounded context implements the platform's flagship supplier-vs-supplier discount and price comparison engine. It manages pricing tiers, quotas (maximum active comparison spreadsheets, concurrent session device caps), self-serve upgrade requests, subscriptions, user seat assignments, and session eviction.

## Feedback fixes (2026-10-29)

- Comparison selection uses `EntitlementFor().MaxActiveFiles` in both submission and execution. The independent ten-file ceiling is removed; the current effective entitlement permits 100 files. These are supplier spreadsheet files, not a limit on product rows.
- Results support product/code search, offer availability, catalog linkage and winning supplier filters. Filter links and pagination preserve the selected criteria. Head-to-head filters use a responsive grid, explicit outcome selection and exact monetary price bounds.
- Head-to-head exports the report as an Excel workbook (`.xlsx`), not CSV: money and discounts are numeric cells with number formats, the header row is frozen and filterable, the sheet is right-to-left for the Arabic report, and a second sheet carries the summary statistics. Every row matching the current filters is exported before pagination, including all report columns. Export and result requests validate selected IDs against the caller's visible files. `export=csv` is still accepted so saved links keep working, and also downloads a workbook.
- Market upload-date filters include both ends of the selected date range in Africa/Cairo time. Listing, totals, cache keys and pagination share the date criteria. Market typing no longer reloads the board (see "Market-board UI rebuild (2026-11-14)"): cancellation, composition handling and stale-response protection apply to the suggestion dropdown.

## Schema Mapping

- **PostgreSQL Schemas:** `compare`
- **Migrations:** `087_compare_plans.up.sql`, `088_compare_files.up.sql`
- **Tables Owned:**
  - `compare.plans` — Compare engine subscription plans (e.g. `compare-customer-basic`, `compare-vendor-pro`, `compare-enterprise`).
  - `compare.plan_features` — Plan quotas and capabilities (`max_active_files`, `max_concurrent_sessions`, `ai_matching_enabled`).
  - `compare.plan_requests` — Self-serve plan requests submitted by organizations for admin approval.
  - `compare.subscriptions` — Active and historical organization/user subscriptions with billing periods.
  - `compare.subscription_users` — Seat assignments for multi-seat subscriptions.
  - `compare.user_sessions` — Active client sessions and device tracking for concurrent login cap enforcement.
  - `compare.files` — Uploaded supplier spreadsheets (`.xlsx`, `.xls`, `.csv`) with statuses (`uploaded`, `mapping`, `ready`, `failed`, `archived`).
  - `compare.file_rows` — Parsed product rows, prices, discounts, and matched catalog product IDs.

## Invariants & Rules

1. **Currency Invariant (Rule R1):** `compare.plans.currency` defaults to `'EGP'`. The platform operates on single-currency `money.Amount`; the column exists for Laravel schema parity and must not introduce multi-currency conversion logic.
2. **Quota Invariant (Task 2.1 / `/what-in` parity):**
   - Customer Basic Plan: `max_active_files = 8`, `max_concurrent_sessions = 1`.
   - Vendor Pro Plan: `max_active_files = 22`, `max_concurrent_sessions = 5`.
   - Enterprise Plan: `max_active_files = 100`, `max_concurrent_sessions = 20`.
3. **Session Eviction Parity (§2.1.5 / `SessionService.php`):** When a user logs in and exceeds their allowed `max_concurrent_sessions`, the platform **evicts the oldest active session** (setting `is_active = false` and recording `logged_out_at`) rather than blocking the login attempt.
4. **Unified Entitlement Gate:** Feature checks in UI and HTTP handlers must read `compare.Service.EntitlementFor` rather than inspecting plan slugs directly.
5. **Archive Retention Policy (Task 2.2 / Laravel Parity):**
   - Active files are those with `status != 'archived'`.
   - When an upload exceeds `Entitlement.MaxActiveFiles`, the service layer automatically archives the oldest active files (`status = 'archived'`, sets `archived_at = now()`, appends ` - مؤرشف X` to supplier label, and sets reason).
   - The user receives a flash notification detailing which older files were archived.
   - Users can manually rename, archive, unarchive (restore), or delete files at any time.
6. **Upload Size Cap:** Direct uploads are capped at 20MB (`.xlsx`, `.xls`, `.csv`). This is an interim mechanism that will plug into the Phase 4 chunked upload pipeline.
7. **Row Level Security (Rule R8):** `compare.plan_requests`, `compare.subscriptions`, `compare.files`, and `compare.file_rows` enforce tenant isolation via `platform.tenant_visible(organization_id)`.
8. **Automatic Column Detection & Mapping (Task 2.3 / Laravel ColumnDetector Parity):**
   - Implements bilingual Arabic and English/Technical header recognition across 12 canonical fields (`product_id`, `product_name`, `description`, `price`, `cost_price`, `discount`, `quantity`, `sku`, `unique_id`, `barcode`, `alert_price`, `alert_discount`).
   - Cleans BOM and zero-width characters, runs Arabic normalization, and computes similarity scores (exact match = 1.0, threshold > 0.65).
   - Scans leading spreadsheet rows (`FindBestHeaderRow`) to automatically detect table headers when files contain banners or metadata rows.
   - Validation requires `product_name` and at least one of `price` or `discount` to be mapped.
   - Persists user-confirmed mappings via `POST /compare/files/{id}/mapping`.
9. **Deterministic Matching Engine & Knowledge Scoping:**
   - Resolves uploaded spreadsheet rows against master catalogue products using the unified matching architecture (`matching.Service` via `compare.Matcher`, scoped to `WorkflowCompare`).
   - In offline test environments where `compare.Matcher` is unwired, gracefully falls back to deterministic in-memory indexing (`productmatch.MatchAll`).
   - Match decisions project canonical columns via `matchflow.Columns(dec)` (`matched_product_id`, `match_state`, `match_basis`, `match_revision`). `matched_product_id` is set if and only if the decision is accepted/confirmed; for any other state (`needs_review`, `ambiguous`, `no_candidate`), it is reset to `NULL`.
   - **Knowledge Scoping & Manual Corrections**: Reviewer confirmations and manual row links persist to `catalog.match_knowledge` scoped to the organization (`Scope.EffectiveOrg`), auto-resolving future uploads with identical row fingerprints without cross-tenant data leakage.
   - **AI Gateway Independence (Rule R3)**: Deterministic matching runs 100% locally with zero external AI dependency.
10. **Multi-Supplier & Head-to-Head Comparison (Task 2.5):**
    - Multi-supplier analysis over files up to the effective entitlement limit computes best price, best discount, best net price after discount, and best supplier per item.
    - Aggregated metrics include total unique products, average discount, and potential savings.
    - Head-to-head comparison between two suppliers computes shared product count, better count, quality score (`better/shared * 100`), source total, target total, and net savings.
    - 5 Market comparison filter modes (`all`, `lower_discount_than_market`, `equal_to_market`, `higher_discount_than_market`, `exclusives`).
    - Integrated into Customer sidebar (item 6 "مقارنة الخصومات") and Vendor sidebar (items 24 "مقارنة الخصومات" and 25 "خصومات السوق").
11. **AI Enhancement Integration (US9, T127):**
    - Asynchronous AI enhancement is routed through `matching.Service.StartEnhancement` on unresolved-but-resolvable residue rows via `compare.AIApplier` when `Entitlement.AIMatchingEnabled` is active.
    - Settled deterministic rows are excluded from AI dispatch; high-confidence deterministic matches are never overwritten.
    - AI proposals are strictly validated through the product identity gate (`Gate.Evaluate`, path `AI`) and applied using revision compare-and-set. Answers outside a row's declared candidate options are rejected.
    - Strict deadline classes (30s/90s/180s) and cost budgets are enforced. If the AI Gateway is unavailable or timed out, file matching remains 100% functional with deterministic outcomes.

## Endpoints & Routes

- `GET /compare` — Public plans and comparison tier pricing.
- `POST /compare/subscribe?plan={slug}` — Subscribe / request compare plan.
- `GET /compare/tool` — Access the comparison tool interface (gated by `EntitlementFor`).
- `POST /compare/upload` — Upload supplier comparison spreadsheet (enforces 20MB limit and active file quota).
- `POST /compare/files/{id}/rename` — Rename supplier label for a file.
- `POST /compare/files/{id}/archive` — Manually archive a file.
- `POST /compare/files/{id}/unarchive` — Restore an archived file.
- `POST /compare/files/{id}/delete` — Soft-delete a file.
- `POST /compare/files/{id}/mapping` — Save and apply confirmed column mapping for a spreadsheet.
- `POST /compare/rows/{id}/match` — Manually link an uploaded row to a master catalog product.
- `POST /compare/run` — Execute multi-supplier analysis on selected files.
- `GET /compare/results` — View multi-supplier comparison results table and summaries.
- `GET /compare/head-to-head` — Head-to-head comparison view between two suppliers.
- `GET /market-discounts` — Market-wide approved discounts and supplier comparison.

## Search stability (2026-09-30)

### Market-board repair (2026-10-23)

The default order is warehouse upload date descending, with a stable row-ID
tie-breaker, including during search. Relevance and explicit price/discount
orders remain selectable. The indexed search checks imported names and both
catalogue languages first. Fuzzy catalogue retrieval is attempted only when
the filtered direct search has no results, avoiding up to 500 ms of candidate
retrieval on ordinary searches. Totals use the same filter as rows, including
fuzzy candidates. Punctuation-only normalized terms cannot match every row.
Typing uses a 250 ms debounce; cancellation, stale-response suppression,
Arabic composition and input-focus retention are covered by browser tests.

Other GET filter searches wait 450 ms after typing pauses. (Market-discount searches used to wait 250 ms; since 2026-11-14 the board does not search while typing at all, see "Market-board UI rebuild".)
Each form owns its debounce timer, composition input waits until committed, and
editing or submitting cancels pending search work. Select controls with
`data-autosubmit` issue one request rather than also triggering the generic filter
submit. Short queries retain the existing three-character minimum; clearing the
query refreshes the unfiltered results.

### Market-board rewrite (2026-11-01)

خصومات السوق opened slowly because the page paid for a scan of every row before
it could show twenty-four of them. Measured on 100,000 live rows, two vCPUs:

| step | before | after |
| --- | --- | --- |
| default ordering (newest) | 118.6 ms (seq scan + hash join + sort) | 0.06 ms (index scan) |
| highest discount | 108.1 ms (sort) | 1.06 ms (index scan) |
| price ascending | ~58 ms (sort) | 0.47 ms (index scan) |
| pager total `COUNT(*)` | 38.0 ms, on every cold view, in the request path | cached 3 min; ~0 ms |
| supplier dropdown | 0.6 ms | cached 5 min; ~0 ms |
| **cold page view** | **~160 ms of database CPU** | **0.3–1 ms (3.1 ms at page 500)** |

Three changes:

1. **The upload date is on the row.** `compare.file_rows.file_uploaded_at` is a
   copy of `compare.files.created_at`, filled by a trigger
   (`compare.file_rows_set_uploaded_at`, migration `246`) so every writer gets it.
   A file's `created_at` never changes, so there is no update anomaly; a
   re-upload copies rows into a new file. This is what lets "newest" and "oldest"
   be index scans — no index on `file_rows` could ever order it by a column on
   `files`. `oldest` is the same index read backwards, which is why both ORDER BY
   clauses spell out `NULLS LAST` / `NULLS FIRST`.
2. **The discount index matches the code again.** The index from migration 190
   clamped the discount with `> 0 AND < 100` while the listing clamps with
   `>= 0 AND <= 100` (so a genuine 100% line prints as 100, not 0). The two
   expressions differ, so the index had stopped matching the ORDER BY and sorting
   by "الأعلى خصماً" was a full sort. Nothing failed — it was just a hundred times
   slower. `TestMarketDiscountSortMatchesItsIndex` and
   `TestMarketNewestSortMatchesItsIndex` now pin both orderings to their indexes.
3. **Rows first, and the total under a deadline.** The listing is read before the
   count; the count runs against `marketCountBudget` (1.2 s) and is cached under
   a key that carries a **board stamp** — one cheap aggregate over
   `compare.files` that changes when a temporary warehouse is uploaded, archived,
   deleted or restored. Prices are still never cached. When the count cannot be
   read, the board renders its rows with `TotalKnown = false`: the header shows
   `—` instead of a count, the pager becomes a plain previous/next pair, and the
   reader still gets the prices. A failed supplier list is logged and omitted
   rather than failing the page.

The fuzzy catalogue retry is now decided by the rows (nothing matched) instead of
by the count, which removes the last dependency between the page and its total.

**It also runs on a database that has not had migration `246` yet.** The board is
the only screen that reads `compare.file_rows.file_uploaded_at`, and a deploy can
serve traffic before its migrate step applies that column — the server starts as
the least-privilege role, which cannot run DDL. On such a database the listing
failed with SQLSTATE 42703 and the page answered 503 for the whole window. Now
the ordering is chosen at runtime: `ListMarketDiscounts` takes the undefined
column as the signal, logs
`compare.file_rows.file_uploaded_at is missing (migration 246 has not been
applied)`, and re-runs on the pre-246 ordering (`compare.files.created_at`) —
the same rows in the same order, sorting instead of using an index. The fallback
is a ten-minute window rather than a latch, so a process that started before the
migration picks the fast path up on its own once it has run. Every other sort
reads no new column and is unaffected.

Boosted filter responses preserve the active search input, focus, selection and
scroll position. Older responses are discarded when the form values have changed,
so a slow search cannot replace newer input or update the URL with an old query.
GET filters do not inherit the eight-second mutation submit lock. A server outage
or rate limit leaves the current screen usable without repeatedly reloading it.
The browser regressions in `scripts/test-session-search.cjs` exercise these flows
with the real HTMX, CSP/Trusted Types, Alpine and shared application scripts.

## Market-board UI rebuild (2026-11-14)

خصومات السوق (`/market-discounts`) lagged although its SQL was already fast (see
"Market-board rewrite"). The cost was in the front end: every typing pause
(250 ms) submitted the whole GET form through the generic filter machinery
(`actions.js` `queueFilterSearch` -> `requestSubmit` -> `boost-nav.js`), which
re-rendered the page and swapped all of `<main>`; each response rendered every
offer twice (a list and a grid, one hidden with `x-show`), so a 96-row page was
192 cards; the cards were `.glass-panel`s with shadow/transform transitions and
no `content-visibility`; dates, numbers and selects auto-submitted the whole
page; and "أعلى خصم" was the maximum of the *current page*. This replaces the
front end. The SQL, indexes and cache semantics are unchanged except where
stated below. **This supersedes the 250 ms typing debounce described above:
typing no longer touches the board.**

**Behaviour.**

- Typing shows a dropdown of suggestions under the search box (ARIA combobox:
  `role=combobox`, `aria-expanded`, `aria-controls`, `aria-activedescendant`,
  listbox of options; Up/Down/Home/End/Enter/Escape/Tab; IME composition
  respected; 200 ms debounce; the previous request is aborted and a revision
  counter drops a stale answer). The board changes only when the reader commits:
  Enter, the first line "عرض كل النتائج لـ «…»", or picking a suggestion.
  Clearing the box (native clear button) is also a commit.
- Picking a *product* suggestion filters the board to that catalogue product
  (every warehouse's offer for it) and clears the typed text; the filter shows
  as a removable chip "الصنف: <name>". A suggestion for an *unmatched* file name
  commits that name as a text search.
- Only the results region updates on any filter, sort, page or page-size
  change: `<section id="md-results" aria-live="polite">` holds the three header
  numbers, the active-filter chips, the offers and the pager. The header, the
  controls and the sidebar are never re-rendered. The URL follows (`pushState`),
  so a result is shareable and the back button restores it.
- List and grid are one markup: each offer is one `<article class="md-offer">`;
  `.md-offers.is-list | .is-grid` is the layout. Switching is a class change,
  remembered in `localStorage` (`d24_market_view`) and written to the URL with
  `replaceState` (`view=`); no request.
- Numbered pagination (`components.B2BPagination`) is swapped in place; the
  next page is prefetched on hover/focus into an in-memory map (6 entries, 30 s);
  after a swap focus moves to the visually hidden results heading and the results
  scroll into view only if they are above the viewport (`prefers-reduced-motion`
  honoured). While loading, `aria-busy="true"` dims the old results and the
  region keeps its height. A failed refresh keeps the old results and shows an
  alert.
- Dates, price and discount ranges live in the collapsible "فلاتر متقدمة" panel
  and apply with its button (or Enter inside it); they no longer auto-submit.
  The warehouse box (datalist) and the sort select commit on `change`.
- Cards are plain surfaces with `content-visibility: auto` and no shadow or
  transform transitions; `is-hot` (>= 40 %) keeps its look.

**Server.**

- `MarketDiscountsResults` (`pages/market_discounts_results.templ`) is the whole
  results surface. `MarketDiscountsPage` renders it inside `#md-results`. A
  request with `HX-Request: true` and `HX-Target: md-results` gets only that
  component; both responses carry `Vary: HX-Request, HX-Target`. The page script
  (`static/js/market-discounts.js`, loaded with the CSP nonce) uses `fetch` and
  sets those two headers itself, and inserts HTML through
  `window.dawaHTML.fromServer` (Trusted Types). The form carries
  `data-no-filter data-no-boost`, so `actions.js` and `boost-nav.js` leave it
  alone. Without the script the page is still a plain GET form with real links.
- `parseMarketDiscountsFilter(r)` (`ui/market_discounts_handlers.go`) is the one
  interpretation of the query string for the page, the fragment and the suggest
  endpoint. Invalid values are ignored; unknown sorts fall back to `newest`;
  discounts are capped at 100 and `NaN`/`Inf` are refused.
- **"أعلى خصم" is board-wide.** `CountMarketDiscounts` now returns
  `MarketCount{Total, MaxDiscount}` from one scan:
  `SELECT COUNT(*), COALESCE(MAX(<clamped discount>), 0)` over the same FROM and
  clauses. The clamped expression is the listing's own, so the header never
  prints a number the cards refuse to print. It is cached under the same key
  (`compare:market:count:v6:<stamp>:<fingerprint>`, bumped from v5 because the
  cached value changed shape) and the same `marketCountBudget`;
  `MarketDiscountsResult.MaxDiscount` is meaningful only with `TotalKnown` and a
  non-zero count, otherwise the header shows `—`. `calculateMaxDiscount` is gone.
- **Product filter.** `MarketDiscountsFilter.ProductID` (query `product`):
  `r.matched_product_id = $n AND p.id IS NOT NULL`. The second condition keeps
  the eligibility the LEFT JOIN already applies (accepted/confirmed/unset match
  state, product not deleted), so the rows are exactly the ones shown under that
  product's name. It uses `compare_file_rows_matched_product` (migration 243);
  `TestMarketProductFilterCanUseTheCatalogueLinkIndex` shows, with sequential
  scans disabled, that listing and count can reach it. The product id is part of
  the count's fingerprint and of every pager and chip URL. The product's name
  for the chip is read by `MarketProductNames` (a primary-key lookup, only when
  the filter is set).
- **`GET /market-discounts/suggest?q=...`** returns an HTML fragment
  (`MarketSuggestions`, templ) of at most 8 lines. Access is the page's: no
  session -> 401, a customer account or an unentitled organization -> 403 (it is
  an XHR, so never a redirect and never data); staff always. Fewer than 2
  characters returns an empty 200 without touching the database; 128 is the
  maximum. The dropdown has **no query of its own**: it reads the board's first
  page (96 rows, the default newest order) through the same service path the
  board's search uses (`listMarketRows`: indexed text search, then the catalogue
  retry), and groups those rows in Go by `matched_product_id` (unmatched offers
  by normalised file name): display name (catalogue AR/EN by language, else the
  file name), product id, offers, warehouses, best discount, lowest public price
  (`money.Amount`). No COUNT and no deadline of its own (the request context and
  the pool's `statement_timeout` bound it); the page script aborts a suggestion
  that has not answered in 8 s and shows the error note instead of
  "جارٍ البحث..." forever. On error the fragment is the "view all" line plus a
  "تعذّر جلب الاقتراحات" note, never a 5xx page. Nothing is cached: prices are
  never cached on this board.
- **Why the dropdown failed in production (2026-11-15).** A dedicated grouped
  query under a 400 ms, then 1.5 s, budget answered "تعذّر جلب الاقتراحات" on
  every keystroke; without the budget it sat on "جارٍ البحث...". The cause was
  the search clause shared by every board read: the catalogue arm was
  `r.matched_product_id IN (SELECT … catalog.products …)` inside an `OR` with
  the row-name match. A hashed SubPlan cannot be an index arm, so no index served
  the `OR`, and every search that needed all matches (the COUNT, «الأكثر صلة»,
  the old suggestion query) read every `compare.file_rows` row through
  `platform.normalize_arabic`. It is now `= ANY(ARRAY(SELECT …))` (an InitPlan),
  and the planner BitmapOrs `compare_file_rows_market_name_trgm` with
  `compare_file_rows_matched_product`. Measured on 600,000 rows (750 matches for
  «يوني»): COUNT 404 -> 41 ms, relevance page 411 -> 52 ms, newest page 37 ms
  (unchanged); identical row counts; `market_matching_test.go` 18.6 s -> 0.3 s
  against that data. Two-letter queries still scan (pg_trgm needs three
  characters to use the index): ~1 s for COUNT/relevance there, while the
  dropdown's newest read stays ~120 ms.
- Strings are bilingual keys (`market.board.*`, `market.suggest.*` in
  `internal/shared/i18n/catalog_market_board.go`).

**Tests.** Handler (page vs fragment, `Vary`, one article per offer, invalid
values ignored, product chip), suggest access (401/403 for anonymous, customer,
unentitled; <= 8 lines; empty for one character; failure note), the query
builders, the service (board-wide maximum cached with the count, unknown without
it, product name, suggest limits and failure) and, against Postgres,
`test/integration/market_board_rebuild_test.go` (product filter, COUNT+MAX,
grouped suggestions, a private compare upload never appears).
`scripts/test-market-discounts.cjs` is the browser regression (needs
`go run ./scripts/pagespeed`): typing makes no board request, dropdown keyboard
navigation, commit swaps only `#md-results`, a stale suggestion and a stale
results response are ignored, pager prefetch and back button, layout switch
without a request, phone overflow.

## Shared Matching (2026-08-25)

`compare`'s normalisation and string-similarity helpers now live in
`internal/shared/productmatch` (`NormalizeText`, `FirstMeaningfulWord`,
`TextSimilarity`), carried across unchanged. They were duplicating the engine
that `ingest` already had, and two implementations of "are these the same product
name" drift invisibly until two features disagree about the same spreadsheet.

`compare`'s DB-backed strategy ladder (`MatchLadder`) stays in this module:
candidate retrieval needs SQL and is legitimately module-owned. What is shared is
the scorer, not the retrieval.

The engine itself was promoted from `modules/ingest/engine` to
`internal/shared/productmatch` so `ingest`, `compare` and `smartorder` all use
one implementation. See `docs/modules/smartorder.md`.

## Shared UI reliability (2026-09-30)

Remote comboboxes and the comparison tool's instant search invalidate pending
responses when input, selection, dependent filters or the owning page changes.
Aborting a request is an optimization; a request revision is the final guard
when cancellation is unavailable or the response has already arrived.

Flash notices and tab changes preserve HTMX history state. Mobile notifications
fit narrow RTL viewports, provide readable semantic borders, a 44px dismiss
target, and screen-reader status/alert announcements. The malformed half-step
margin utility no longer hides neighboring CSS declarations.

Import progress stores its snapshot callback before opening SSE, so failed
streams retain polling callbacks. Polls carry `X-Dawa-Background: 1`; detached
progress bars close their stream and cancel polling, drift and completion
callbacks. `scripts/test-ui-stability.cjs` contains the regression fixtures.

## Product Matching Rework & Equivalence Grouping (2026-10-01)

Per Product Matching Rework User Story 6 (FR-038, FR-040, FR-041):

1. **Grouping Gate & Equivalence Basis (`group_basis`)**:
   - Comparison grouping across head-to-head and multi-supplier analysis requires verified pack-level identity agreement.
   - Rows group only when they share the same master catalogue product ID at pack granularity (`canonical_pack`), or when `productmatch.SameSellableItem` confirms identity equivalence across source files (`source_equivalence`).
   - Shared prefix, manufacturer, or short brand alone never groups items into a comparison row.
   - Items absent from the master catalogue group safely with `source_equivalence` without fabricating a canonical catalog link.

2. **Price Comparability & Selling Units**:
   - Differing pack sizes and commercial selling units (e.g. Strip vs Box) are comparable only through validated conversion relationships from `catalog.pack_relationships` via `productmatch.Convert`.
   - Converted prices use exact rational arithmetic (`money.Amount.MulRatio`) without `float64`.
   - Differing packs lacking an active bridging relationship are marked "not directly comparable" (`not_comparable = true`, `group_basis = 'not_comparable'`), and excluded from savings totals (`TotalSavings` and `TotalPotentialSaving`).
   - The UI displays explicit bilingual badges for `group_basis` and marks non-comparable rows with "غير قابل للمقارنة المباشرة" (Not directly comparable).

3. **Stale Link Invalidation (FR-041)**:
   - Rerunning or rematching a row projects via `matchflow.Columns(d)`. When the latest outcome is non-accepted (`needs_review`, `ambiguous`, `unresolved`), `matched_product_id` is set to NULL, preventing stale associations from surviving.


## Matched temporary warehouses and market search (2026-10-04)

Super admins can run `POST /admin/temporary-warehouses/review-all` to review and
save columns and rematch every product in every non-deleted platform warehouse,
including vendor uploads and archived files, independently of pagination and
page filters. Saved mappings are retained; missing required columns use header
detection, and uncertain mappings are reported for manual review. Each file's
replacement is atomic and guarded against concurrent changes. Archived files
retain their status, timestamp and reason. Matching uses the existing shared
engine and deterministic fallback, without forcing unsafe catalog links.

Progress and failed file IDs are stored in a separate `temp_warehouse_review`
import run. Work runs sequentially in the server background; closing the browser
does not cancel it. After a server restart, the initiating admin can press the
button again to resume the saved checkpoint (stale runs recovered as failed can
be rerun). Migration 244 permits organization-free platform review runs and
prevents multiple active platform-wide review records. The active filter includes
every non-archived status; searching preserves status, and summary counts ignore
only status while retaining uploader, source and search filters.

Temporary warehouse imports, remapping and reprocessing resolve every extracted
product row through the shared catalog matching service before publishing it.
Accepted/confirmed decisions link to the catalog; ambiguous or unmatched rows
retain the file name without inventing an association. Canonical decisions and
run identifiers persist with the rows. Prices use exact decimal parsing.

Row replacement and the ready state commit in one transaction. A concurrent
rename, remap, archive or deletion rejects stale replacement. A failure preserves
previous rows, and a late background failure cannot overwrite completed work.
Stored uploads are located by their exact storage key, including the configured
temporary warehouse directory; a missing source never selects another workbook.

Market search uses public catalog matching candidates (no private organization
aliases), a short candidate cache, a 500 ms context deadline, and normalized
indexed text fallback. All query words must match a file or catalog name, in any
order; SQL wildcards are literal input. Relevance is the default sorting mode.
List and grid cards lead with the localized accepted catalog name and show the
original supplier text beneath it. The source remains ready, active temporary
warehouses only, never private comparison uploads.

**Fixed 2026-10-09: word matching lost its wildcards.** The word pattern was
normalised as a whole, and `platform.normalize_arabic` turns `%` into a space and
trims it. Each word therefore became an exact match on the whole name, so a
partial query such as one word of a longer product name found nothing. The
wildcards now sit outside the normalisation, `'%' || lower(normalize_arabic(word)) || '%'`,
and normalisation strips every LIKE metacharacter from the word itself, so no
escaping is needed. Regression: `TestMarketSearchKeepsWordWildcardsOutsideNormalisation`
(`internal/modules/compare/postgres/market_search_query_test.go`).

Resumable sessions require the uploader's identity and organization. Mapping
requests must name a file belonging to that session; failed processing cannot
report successful mapping or commit. These rules apply through the shared admin,
my, team, user, plan and legacy warehouse route handlers.

Migration 243 adds the raw-name/catalog-name trigram indexes and catalog-link
index. Existing stored warehouses gain decisions when reprocessed/remapped;
this change does not silently rematch production history during migration.

The market board's identity and pagination unit is `compare.file_rows.id`, not
`matched_product_id`. Several rows and warehouses may link to the same catalog
product. Each remains a separate card with its own supplier, prices and discount;
counts and pagination include every eligible offer. Unmatched offers remain
visible, with no catalog button. Catalog candidate IDs are deduplicated only for
search lookup; offer rows are never collapsed by product.

## Literal discount comparisons and bounded uploads (2026-10-09)

Discount comparisons now rank by the imported percentage points, independently
of list or net price. Head-to-head equality compares integer hundredths of a
point, avoiding binary rounding that could hide a 0.01 difference. Multi-supplier
winners use the highest discount; equal discounts use net price as a tie-breaker.
Market benchmark counts and detail lists share one classification and choose
one highest-discount offer per supplier, normalizing case and whitespace.

XLSX comparison uploads, temporary warehouses, previews, remapping and review
read stored cell values without Excel display formatting. A stored `0.25`
remains `0.25`, including when its Excel style displays `25%`. Text `25%` means
25 percentage points. Parsing is shared across both upload paths and supports
Arabic digits and decimal separators. No fraction-to-percent rescaling occurs.
Out-of-range or malformed cells retain the existing zero fallback rather than
being clamped into fabricated 100% offers. Database precision remains two
fraction digits; higher precision is rounded by the existing decimal parser.

Valid 100% discounts remain visible on the market board. Discount benchmarking
includes discount-only rows; monetary intelligence still excludes unusable
zero-net offers from its price baseline. Percentage displays and market filter
URLs preserve both fractional digits instead of rounding to one.

Detached comparison parsing is bounded to four concurrent files across requests.
Queued files get a fresh processing deadline after acquiring a slot. Late failure
updates use the guarded repository operation and a separate short context, so
completed/remapped/archived files cannot be overwritten by a stale failure.
Mapping previews inspect at most 200 rows after the mandatory security scan.

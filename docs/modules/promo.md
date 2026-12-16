# Module: Promo, Offers & Ads

## Overview

The `promo` bounded context handles promotional campaigns, vendor discount configurations, sponsorship tier packages, banner advertisements, and impression/click analytics.

## Schema Mapping

- **PostgreSQL Schemas:** `promo`
- **Migrations:** `009_promo.up.sql`
- **Tables Owned:**
  - `promo.offers` — Tenant-owned discount promotions (percentage or fixed).
  - `promo.offer_products` — Product mapping relationships.
  - `promo.offer_packages` & `promo.offer_sponsorships` — Paid promotion tiers and active vendor sponsorships.
  - `promo.ads` & `promo.ad_clicks` — Display advertisement banners and engagement tracking.

## Invariants & Rules

1. **Exact Minor Unit Pricing:** Percentages and fixed discounts are processed with `money.Amount` minor unit arithmetic (basis points for percentage discounts).
2. **Impression & Click Auditing:** Views and click counters are updated atomically without blocking customer reads.
3. **Tenant Row Level Security:** Vendor offers and sponsorships are isolated with `FORCE ROW LEVEL SECURITY`.

4. **Special offers are soft-deleted (2026-09-27):** a vendor delete sets
   `deleted_at` and clears `is_active`. The old hard `DELETE` failed for any
   offer that had been ordered (`commerce.orders.offer_id` is `ON DELETE
   RESTRICT`). Every read path filters `deleted_at`; the admin trash restores it.
5. **Offer moderation notifications:** admins holding `promo.offer.view` are
   notified when a vendor adds a special offer (`admin.special_offer.submitted`);
   the vendor is notified on approve/reject/request-changes. The admin handlers
   load the offer under `database.AsSystem`, without which RLS hid it and the
   vendor notification never fired.

## Endpoints

- `GET /api/v1/promo/offers` — List all running promotions across the marketplace.
- `POST /api/v1/promo/offers` — Configure a new vendor discount offer.
- `GET /api/v1/promo/offers/{id}` — Get offer details and increment view count.
- `POST /api/v1/promo/offers/{id}/click` — Record click event on an offer.
- `GET /api/v1/promo/packages` — List available sponsorship tiers.
- `GET /api/v1/promo/ads` — List display advertisements.
- `POST /api/v1/promo/ads/{id}/click` — Log ad click analytics.

## Rebuild V2 changes

- **`promo.offers` is the only offer table** (062, 065). `admin_status`
  (`pending|approved|rejected`) gates commerce: storefront queries
  (`ListActiveOffers`, `ListOffersForProduct`, `ListOffersVisibleTo`) require
  `approved`. `min_order_amount` is the canonical minimum; `min_order_value`
  was dropped in 065.
- **Price authority:** `promo.EffectivePrice(listPrice, op, offer)` is the one
  resolver for what a pharmacy pays (custom_price > custom_discount_amount >
  custom_discount_percentage > offer-level discount). Order lines snapshot the
  result (063), never re-derive it.
- **Special offers merged (065):** `special_offers/_products/_locations` are
  gone. Rows migrated into `offers`/`offer_products`/`offer_location_covers`
  with `source = 'special'`; the vendor special-offer API reads only
  `source = 'special'`. Mapping contract:
  - status: `draft` → `is_draft`, `active` → `is_active`, else inactive;
  - discount fields → `discount_type`/`discount_value`;
  - dates → `starts_at`/`expires_at` (TIMESTAMPTZ);
  - **day_of_week shifted from legacy 1..7 to 0..6 (0 = Sunday)** — repo
    methods convert at the boundary (`+1`/`-1`).
- **Buyer offer rule (2026-09-13, replaces `ListOffersVisibleTo`):** one set of
  SQL predicates in `postgres/buyer_offers.go` (`offerRule`) decides which
  offers a buyer sees and may buy. `ListBuyerOffers` ANDs them (filtered,
  counted and paged in SQL) and `OfferVerdict` selects each as a column, so the
  offers board, offer detail, add-to-cart, checkout, both dashboards and Capsule
  cannot disagree. An offer is buyable when:
  1. it is live: not deleted, active, not a draft, `admin_status = approved`,
     inside its dates;
  2. its supplier is an approved `vendor|supplier|company|agency`;
  3. its branch, if it names one, still exists, is not inactive and is the
     supplier's (a deleted branch hides the offer; the supplier's offer card says
     so);
  4. it is not the buyer's own;
  5. (buying) a supplier branch it ships from holds an institutional work
     connected to the buyer branch's — the catalogue's rule;
  6. (buying) coverage for **today's weekday**: if the offer has approved active
     `offer_location_covers`, one for today whose city is the branch's or whose
     radius contains it; otherwise the supplier's weekly coverage, passed in as
     the sets `workflow.VendorBranchesServing` resolves (`OrgWideIDs` = rows with
     no branch, which cover branch-bound offers as `ServesPoint` does).
  Visitors browse rules 1–3. Sponsored offers (`item_type = 'offer'` only) rank
  first. Tested against a real schema by `TestBuyerOfferRule`.
- **Canonical projection:** `offerColumns` + `scanOffer` in
  `postgres/offers_products.go` — every offer SELECT reuses it.

## Ad click destinations (security fix 2026-09-24)

`Ad.ResolveClickURL` follows `target_url` only when it is a plain same-site path; anything else (an absolute URL, `//host`, `/\host`) falls back to the click-target type. The screens only ever store local paths, but the JSON API accepts any string and `/ads/click/{ad}` redirects to it.

## Sponsorship credits and package payments (Batch 2, S24)

- `CreateSponsorshipRequestReserved` writes the request and takes its credit in one transaction. The
  credit UPDATE locks the purchase row. A refused credit leaves no request behind.
- The batch variant (`CreateSponsorshipRequestsReserved`) writes all requests and takes their combined
  credit together, or nothing.
- `CreateSponsorshipPurchaseWithDebit` writes a paid package's purchase and its wallet debit in one
  transaction. The debit runs in the purchase's transaction (`WalletDebiter` receives the transaction).
  A paid package with no debiter wired is refused. It is never free.
- Tests: `test/integration/sponsorship_reserve_test.go` (eight vendors race three credits, 20 rounds).

## Audit 2026-12 fixes (H1, M2, H4, L1, L2, L13)

- Cancel and reject withdraw a sponsorship request and refund its credit in one transaction, only when the guarded UPDATE matched one row. A cancelled request has `admin_status='cancelled'` (migration 276), so it can never match again. Migration 276 adds a unique index on refund ledger entries per request.
- Vendor ad edits (web and JSON API) share one rule in `Service.UpdateAd`: dates, duration, `is_active` and `admin_status` always come from the stored row; an approved ad's change goes through `SubmitAdEditRequest`. Create ignores caller dates and accepts only the priced durations (7, 15, 30, 60). `target_url` must be a local path. An ad with no organization (platform ad) cannot be edited by a vendor.
- Vendor branch Google Maps links go through `mapsurl.Clean`; the two links are rendered with `templ.URL`.

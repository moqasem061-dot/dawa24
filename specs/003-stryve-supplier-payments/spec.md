# Feature Specification: Pay Suppliers With Stryve

**Feature Branch**: `003-stryve-supplier-payments`

**Created**: 2026-11-29

**Status**: Draft

**Input**: User description: "tmp/plan/stryve-specify-input.md, and make sure to ask me anything remaining so it's done right and we can continue and plan in an ultra-smart security way. I don't want the experience of integrating Stryve in Dawa24 to be unorganized; make sure the admin has controls too and improve the payment methods section we already have. Focus on security: no leaks, no CSP problems, no security threats of any kind. Everything must be written in clear logic, and ask if something may be wrong."

## Background

Stryve is an Egyptian fintech, licensed by the Central Bank of Egypt in partnership with
the Arab African International Bank (AAIB). It gives small businesses (pharmacies,
shops, suppliers) a business account with a wallet and a credit limit (up to
EGP 220,000 for up to 90 days) that they use to pay supplier invoices. Stryve offers
suppliers an integration that creates a payment invoice and sends the buyer to Stryve to
pay it from their own Stryve account.

On Dawa24, a buyer (a pharmacy, or a supplier buying from another supplier) places one
order that is split into one shipment per supplier, and each supplier accepts its own
shipment. Today Dawa24 offers cash on delivery, the Dawa24 wallet, and manual transfer
methods (InstaPay, bank transfer, card, Vodafone Cash) that the admin lists in the
payment methods section.

This feature lets a buyer pay a supplier's shipment with Stryve, **directly from the
buyer's Stryve account to the supplier's Stryve account. Dawa24 never receives, holds or
forwards the money.** Dawa24 connects the two sides: it creates the Stryve invoice in the
supplier's name, sends the buyer to pay it, and records whether it was paid.

## Clarifications

### Session 2026-11-29

- Q: Whose Stryve account receives the money? → A: The supplier's own Stryve account. Dawa24 has no Stryve account in this feature.
- Q: Who connects a supplier's Stryve account to Dawa24? → A: The supplier alone, from its own settings, with no admin approval step.
- Q: When can the buyer pay? → A: Per shipment, once the supplier accepts that shipment. The invoice is for the accepted shipment, so the buyer pays only for what the supplier agreed to send.
- Q: Does an accepted shipment wait for payment? → A: No. It continues normally (preparing, shipping, delivery) whether or not it is paid, like credit today. There is no automatic cancellation for non-payment.
- Q: Can the buyer pay later? → A: Yes, at any time once the invoice exists, from the order page.
- Q: An order with several suppliers? → A: Stryve is offered at checkout only when every supplier in the order accepts Stryve. Each supplier's shipment becomes its own Stryve invoice, and the buyer pays them one after another.
- Q: Does the buyer need a Stryve account? → A: Yes. Both the buyer (to pay) and the supplier (to receive) must be Stryve users. A buyer without an account is offered Stryve's sign-up link.
- Q: Which mobile number identifies the buyer at Stryve? → A: Automatic. Check the branch's phone first, then the ordering user's phone. Use the first one that is a Stryve user and remember it. If neither is, ask the buyer to type their Stryve number; if they have no account, offer sign-up.
- Q: Does Stryve notify us of payments? (updated after Stryve's PDF guide v1.1) → A: Yes, two ways: signed details on the buyer's return link, and an optional server-to-server callback to an address each supplier sets in its Stryve portal. Both only trigger an immediate check (User Story 8); the background schedule below stays as the safety net.
- Q: How do we learn an invoice was paid without a signal? → A: Ask Stryve when the buyer returns from Stryve and when someone opens the order, and re-check unpaid invoices in the background on a graduated schedule: every 5 minutes for the first hour, hourly for two days, then daily up to 90 days.
- Q: Add the Stryve payment status to the ERP API order reads? → A: Yes, in this feature.
- Q: A paid shipment is later cancelled, rejected or returned? → A: Stryve offers no refund through its integration. Dawa24 records "refund due", tells both sides, and the supplier marks it refunded once done outside Dawa24.
- Q: Does the invoice include the supplier's shipping fee? → A: Yes, the full accepted shipment total (goods plus that supplier's shipping fee).
- Q: Who on the buyer side may press "Pay with Stryve"? → A: Any buyer user who can place orders; the payment itself is authorised inside the buyer's own Stryve account.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Supplier connects its Stryve account (Priority: P1)

A supplier that already has a Stryve account opens its payment settings on Dawa24,
enters the integration credentials Stryve gave it, and runs a connection test. On
success, Stryve becomes available to buyers ordering from that supplier. The supplier
can later switch Stryve off for new orders, replace the credentials, or disconnect.

**Why this priority**: Nothing else works until at least one supplier is connected, and
this is where the most sensitive data (the supplier's credentials) enters Dawa24.

**Independent Test**: Connect a supplier against a Stryve test environment, see
"Connected" with the masked identifier, confirm the credentials are never shown again
anywhere, switch it off and on, and disconnect.

**Acceptance Scenarios**:

1. **Given** a supplier user with permission to manage payment settings, **When** they enter valid Stryve credentials and save, **Then** Dawa24 tests the connection with Stryve, and on success shows "Connected" with the date, the last 4 characters of the client ID, and who connected it.
2. **Given** invalid credentials, **When** the supplier saves, **Then** nothing is stored and a clear bilingual message says the credentials were rejected by Stryve, without echoing them back.
3. **Given** a connected supplier, **When** anyone (supplier staff, a Dawa24 admin, or an API client) views the settings, exports data, or reads logs, **Then** the secret parts of the credentials never appear; only "Connected" and the masked client ID.
4. **Given** a connected supplier, **When** it switches Stryve off, **Then** new orders can no longer choose Stryve for its shipments, while its existing unpaid invoices stay payable.
5. **Given** a supplier with invoices still awaiting payment, **When** it tries to fully disconnect, **Then** Dawa24 explains that open invoices exist and lets it either keep the connection until they are settled or cancel the unpaid invoices first (with confirmation); it never silently strands an open invoice.
6. **Given** any connect, replace, switch or disconnect action, **Then** it is recorded in the audit log with the actor, time and outcome (never the credential values).
7. **Given** a connected supplier, **When** someone replaces the Stryve account, **Then** they must re-enter their password (and second-factor code if enabled), the new account becomes active only after 24 hours, every supplier manager is alerted in-app and by email, and any of them can cancel the change during the wait.

---

### User Story 2 - Buyer chooses Stryve and pays each accepted shipment (Priority: P1)

A buyer whose cart contains only Stryve-enabled suppliers picks "Pay with Stryve" at
checkout and places the order as usual. Nothing is charged yet. When a supplier accepts
its shipment, Dawa24 creates a Stryve invoice for that shipment and the buyer can pay it:
they are taken to Stryve right away if they are on the order page, and also get a
notification with a "Pay with Stryve" button. They pay from their Stryve wallet or credit
limit and return to Dawa24, which shows the shipment as paid once Stryve confirms it.

**Why this priority**: This is the core value: buyers get supplier credit through Stryve
and suppliers get paid in full immediately.

**Independent Test**: With one connected supplier and a buyer who has a Stryve test
account, place an order with Stryve, accept the shipment as the supplier, pay as the
buyer, and see the shipment change to "Paid" for both sides.

**Acceptance Scenarios**:

1. **Given** a cart where every supplier has Stryve switched on and Stryve is enabled platform-wide, **When** the buyer opens checkout, **Then** "Pay with Stryve" is offered with a short explanation; otherwise it is hidden and the reason is shown ("Supplier X does not accept Stryve").
2. **Given** an order placed with Stryve, **When** it is placed, **Then** no invoice exists yet and each shipment shows "Payment opens when the supplier accepts".
3. **Given** a supplier accepts its shipment (from the website, the ERP API, or an admin action), **When** the acceptance completes, **Then** exactly one Stryve invoice exists for that shipment, for the accepted shipment amount, and the buyer is notified.
4. **Given** an invoice awaiting payment, **When** the buyer presses "Pay with Stryve", **Then** they are taken to Stryve's own payment page for that invoice, and nothing about the payment is entered on Dawa24.
5. **Given** the buyer returns from Stryve, **When** Dawa24 asks Stryve and Stryve answers "paid", **Then** the shipment shows "Paid" with the date; if Stryve answers "pending", it shows "Awaiting payment" with the button still available.
6. **Given** a request arrives at the return address with any parameters, **When** it is processed, **Then** the invoice is marked paid only if Stryve itself confirms it; the return visit alone never changes the payment state.
7. **Given** an order with three Stryve suppliers, **When** two have accepted, **Then** the buyer sees two payable invoices (paid one after another, each to its own supplier) and one "Payment opens when the supplier accepts".
8. **Given** all shipments of an order are paid, **Then** the order shows "Paid"; if only some are paid, it shows "Partially paid".

---

### User Story 3 - Buyer without a known Stryve account (Priority: P1)

Before the first invoice is created for a buyer branch, Dawa24 finds the buyer's Stryve
mobile number automatically: it checks the branch's phone with Stryve, then the ordering
user's phone, and uses the first one that is a Stryve user, remembering it for next
time. If neither is, the buyer is asked to type their Stryve mobile number; if they have
no Stryve account, they get Stryve's sign-up link and can pay after signing up.

**Why this priority**: Without a matching Stryve account the buyer cannot pay at all,
and the lookup must not leak which phone numbers are Stryve users.

**Independent Test**: Run the three cases (branch number registered; only user number
registered; neither registered) and confirm the right number is used, remembered, and
the sign-up path works.

**Acceptance Scenarios**:

1. **Given** the branch phone is a Stryve user, **When** an invoice is created, **Then** that number is pre-filled on the invoice and remembered for the branch, and the buyer is not asked anything.
2. **Given** the branch phone is not a Stryve user but the user's phone is, **Then** the user's number is used and remembered.
3. **Given** neither is a Stryve user, or no number exists, **When** the buyer presses "Pay with Stryve", **Then** they see an empty mobile number field; on entering a number that is a Stryve user, it is saved for the branch and payment continues.
4. **Given** the entered number is not a Stryve user, **Then** the buyer sees "Open a Stryve account" with Stryve's sign-up link, and the invoice stays payable afterwards.
5. **Given** the buyer wants to use a different Stryve number later, **Then** they can change the remembered number from their payment settings.
6. **Given** any Stryve user lookup, **Then** it is only ever done for the buyer's own branch and user numbers or a number the buyer typed, is rate-limited per buyer, and its result is shown only to that buyer.

---

### User Story 4 - Supplier sees which shipments are paid (Priority: P2)

On its sales orders and shipments, the supplier sees each Stryve shipment's payment
status (awaiting payment, paid with date, cancelled, refund due), and its ERP receives
the same status through the ERP API.

**Why this priority**: The supplier ships before payment (credit), so it must be able to
follow up and reconcile without leaving Dawa24 or its ERP.

**Independent Test**: Accept and pay a shipment, then check the supplier's order page
and the ERP API sales order read for the Stryve status.

**Acceptance Scenarios**:

1. **Given** a Stryve shipment, **When** the supplier opens the order, **Then** it sees the payment status and, when paid, the payment date and Stryve invoice reference.
2. **Given** a supplier's ERP reads its sales orders, **Then** each order carries the Stryve payment status of that supplier's shipment, as an addition that does not change any existing field.
3. **Given** a shipment's payment status changes, **Then** the change appears in the ERP API's "changed orders" read so the ERP picks it up without re-reading everything.

---

### User Story 5 - Changes after the invoice exists (Priority: P2)

Shipments can be cancelled, rejected or returned after acceptance. Before payment, the
open invoice is cancelled at Stryve so it can no longer be paid. After payment, Dawa24
records "refund due" with the amount, tells buyer and supplier, and the supplier marks it
refunded once done outside Dawa24.

**Why this priority**: Without it a buyer could pay for goods that will never arrive, or
a refund could be forgotten.

**Independent Test**: Cancel an accepted unpaid shipment (invoice becomes unpayable at
Stryve), and cancel or return a paid one (refund due appears and can be marked refunded).

**Acceptance Scenarios**:

1. **Given** an unpaid invoice, **When** its shipment is cancelled or rejected, **Then** the invoice is cancelled at Stryve, the "Pay" button disappears, and the buyer is told.
2. **Given** cancelling at Stryve fails or Stryve reports the invoice was paid in the meantime, **Then** Dawa24 does not show it as cancelled; it re-checks, and if it was paid it follows the paid-then-cancelled path.
3. **Given** a paid shipment is cancelled, rejected or returned, **Then** the shipment shows "Refund due: X EGP" to the buyer, the supplier and the admin, and both sides are notified.
4. **Given** a refund due, **When** the supplier marks it refunded (with an optional reference), **Then** the status becomes "Refunded" and the action is audited; the buyer can report "not received" to the admin.

---

### User Story 6 - Admin controls and oversight (Priority: P2)

A Dawa24 admin can switch Stryve on or off for the whole platform, see which suppliers
are connected (never their credentials), suspend Stryve for one supplier, and see all
Stryve invoices with their statuses, refunds due and failed Stryve calls, filtered by
supplier, buyer, status and date.

**Why this priority**: The platform needs a kill switch and visibility for support and
disputes, without ever gaining access to supplier secrets.

**Independent Test**: Toggle the platform switch, suspend one supplier, and use the admin
invoice list to find a specific invoice by order number.

**Acceptance Scenarios**:

1. **Given** the admin switches Stryve off platform-wide, **Then** checkout no longer offers it, no new invoices are created, and existing unpaid invoices remain payable and keep being checked, with a notice to buyers and suppliers.
2. **Given** the admin suspends Stryve for one supplier (with a reason), **Then** that supplier cannot offer Stryve on new orders and is told why, and only an admin can lift the suspension.
3. **Given** the admin views a supplier's Stryve connection, **Then** they see status, masked client ID, connection date, who connected it, the last successful and last failed call; never the secrets, and there is no "reveal" action.
4. **Given** the admin invoice list, **Then** each row shows order, shipment, supplier, buyer, amount, status, created, paid and last checked, and the admin can trigger a re-check of one invoice.
5. **Given** any admin action on Stryve, **Then** it is recorded in the audit log.

---

### User Story 7 - A cleaner payment methods section (Priority: P3)

The existing payment methods section is reorganized so Stryve fits in cleanly: admins see
two kinds of methods, manual (transfer to an account shown to the buyer: InstaPay, bank,
Vodafone Cash, card) and integrated (Stryve, plus the Dawa24 wallet and cash on
delivery as built-ins), each with a clear on/off for checkout and deposits. Long-standing
gaps are fixed along the way.

**Why this priority**: It improves clarity and safety, but Stryve can work without it.

**Independent Test**: Open the admin payment methods page, see grouped methods with clear
switches, edit one and find the change in the audit log, and try to delete a method that
orders use.

**Acceptance Scenarios**:

1. **Given** the admin payment methods page, **Then** methods are grouped into Manual and Integrated, each showing whether it is available at checkout, for wallet deposits, or both.
2. **Given** an admin creates, edits, switches or deletes a payment method, **Then** the change is recorded in the audit log with before and after values.
3. **Given** a payment method used by existing orders, **When** the admin deletes it, **Then** it is archived (hidden from checkout and deposits) instead of removed, so old orders still show their method name.
4. **Given** checkout, **Then** only methods that are active and enabled for checkout are offered and accepted, including the wallet; the page and the server agree on the same list.
5. **Given** an order paid by an electronic method that is still unpaid (such as an unpaid Stryve shipment), **Then** delivery instructions never tell the courier or buyer that it was "already settled electronically".
6. **Given** every success or error message in this section, **Then** it is bilingual.

---

### User Story 8 - Instant payment confirmation from Stryve (Priority: P2)

Stryve can tell the supplier the moment a payment succeeds or fails, in two ways: it sends
the buyer back with signed payment details, and it sends a server-to-server "callback" to
an address the supplier sets in its Stryve portal. Dawa24 uses both as a **signal to check
now**, so "Paid" appears within seconds instead of waiting for the next background check.
Neither signal can mark anything paid by itself: Dawa24 still asks Stryve directly.

The callback is optional per supplier: Stryve allows one callback address per supplier
account, and a supplier that already uses it for its own website keeps doing so and relies
on the return link and background checks.

**Why this priority**: It makes payment confirmation near-instant and covers buyers who
close the browser, but payments work without it.

**Independent Test**: A supplier copies its Dawa24 callback address into the Stryve
portal; a buyer pays and closes the browser before returning; the shipment shows "Paid"
within a minute. A forged callback changes nothing.

**Acceptance Scenarios**:

1. **Given** a connected supplier, **When** a manager opens Stryve settings, **Then** it can create a private Dawa24 callback address, copy it, and replace it (the old one stops working at once); the page explains it is only needed if the supplier does not use Stryve's callback elsewhere.
2. **Given** Stryve sends a callback with a valid signature for one of that supplier's invoices, **Then** Dawa24 checks that invoice with Stryve right away and marks it paid only if Stryve's status answer says paid.
3. **Given** a callback with a missing or wrong signature, an unknown address, a reference that belongs to another supplier, or too few signed fields, **Then** nothing changes, nothing about invoices is revealed, and the attempt is counted for the admin.
4. **Given** a valid callback or return whose amount differs from the invoice amount, **Then** the invoice is not marked paid from it, and the admin is alerted.
5. **Given** the buyer returns from Stryve with signed payment details, **Then** Dawa24 verifies them with the supplier's secret key before using them as a check signal, and the details never appear in logs.
6. **Given** the same callback is delivered many times, **Then** the invoice is checked at most once per minute and its state changes at most once.

---

### Edge Cases

- **Double acceptance**: the supplier double-clicks Accept, or the ERP and the website accept at the same moment. Only one invoice may exist for a shipment.
- **Invoice creation fails** (Stryve down, credentials revoked, rate limit): the shipment is still accepted; the invoice shows "Being prepared" and is retried automatically; the buyer sees "Payment will open shortly"; after repeated failure, the supplier and admin are told to check the connection.
- **Stryve is down when the buyer presses Pay**: the buyer sees "Stryve is unavailable, try again later"; the order is unaffected and other shipments are untouched.
- **Payment confirmed late**: a buyer paid but closed the browser. The background re-check marks it paid later and notifies both sides.
- **Paid after cancellation**: Stryve reports "paid" for an invoice whose shipment was cancelled. It is recorded as paid and immediately "refund due"; it never silently disappears.
- **Amount must match exactly**: the invoice amount equals the accepted shipment amount to the piastre. Any mismatch between what Stryve reports and what Dawa24 expects blocks the paid state and alerts the admin.
- **Supplier replaces credentials with a different Stryve account** while invoices are open: open invoices keep being checked with the credentials that created them until settled; new invoices use the new credentials.
- **Supplier is suspended or the platform switch is off while invoices are open**: open invoices stay payable and keep being checked.
- **Supplier buying from another supplier**: the buying supplier is the buyer for this order and follows the buyer flows, including the mobile-number lookup.
- **Buyer changes branch details** after a number was remembered: the remembered Stryve number stays until the buyer changes it.
- **Return URL abuse**: someone opens the return address with a forged or another buyer's invoice reference. Nothing changes, and no information about other buyers' invoices is revealed.
- **Redirect safety**: the buyer is only ever sent to Stryve's own payment address as configured for the platform; any other address from any source is refused.
- **Old or unpaid forever**: after 90 days of daily checks, an unpaid invoice stops being polled automatically but stays payable and can be re-checked on demand by the buyer, the supplier or the admin.
- **Stryve's rate limit (60 requests per minute per supplier account)**: background checks and lookups never use it up for a supplier so that buyers pressing "Pay" are blocked.

## Requirements *(mandatory)*

### Functional Requirements

**Supplier connection**

- **FR-001**: Suppliers MUST be able to connect their own Stryve account by entering the integration credentials issued by Stryve, and the connection MUST be verified with Stryve before it is saved.
- **FR-002**: Only supplier users with an explicit "manage payment integrations" permission MUST be able to connect, replace, switch or disconnect Stryve; other users, including other organizations and their staff, MUST NOT see or change it.
- **FR-003**: Suppliers MUST be able to switch Stryve off for new orders at any time, replace credentials, and disconnect, with the open-invoice rule in User Story 1, scenario 5.
- **FR-004**: The address of Stryve's service MUST be platform configuration only; no supplier, buyer or admin form may set or change where Dawa24 sends Stryve requests.

**Secret protection (no leaks)**

- **FR-005**: Supplier Stryve credentials MUST be stored encrypted with a platform key that is kept outside the database, and MUST be decrypted only at the moment of a call to Stryve.
- **FR-006**: After saving, credentials MUST never be displayed, returned by any page or API, included in exports, backups shown to users, error messages, notifications, audit entries, or logs; only a masked client ID (last 4 characters) may be shown.
- **FR-007**: Access tokens obtained from Stryve MUST be treated with the same protection as the credentials.
- **FR-008**: The platform encryption key MUST be rotatable without losing existing connections.
- **FR-009**: Dawa24 MUST refuse to start Stryve features when the platform encryption key or Stryve service address is missing or invalid, rather than run insecurely.

**Checkout and invoices**

- **FR-010**: Checkout MUST offer "Pay with Stryve" only when Stryve is enabled platform-wide and every supplier in the order has an active, unsuspended Stryve connection; the server MUST enforce this, not only the page.
- **FR-011**: Placing an order with Stryve MUST NOT charge anything or create any invoice.
- **FR-012**: When a supplier accepts its shipment through any path (website, ERP API, admin), Dawa24 MUST create exactly one Stryve invoice for that shipment in the supplier's Stryve account, for exactly the accepted shipment amount.
- **FR-013**: Shipment acceptance MUST NOT fail or roll back because Stryve is unavailable; invoice creation MUST be retried automatically until it succeeds or the shipment is cancelled.
- **FR-014**: Each invoice MUST carry a Dawa24 reference that is unique and meaningful to the supplier (order and shipment number) and MUST NOT include personal data beyond what Stryve requires.
- **FR-015**: Requests to Stryve that Stryve requires to be signed MUST be signed as Stryve specifies; Dawa24 MUST reject any Stryve answer that does not belong to the invoice it asked about.

**Paying**

- **FR-016**: Buyers MUST be able to pay each invoice at any time from the order page and from the notification, via a "Pay with Stryve" action per shipment.
- **FR-017**: The buyer MUST be sent only to Stryve's payment page at Stryve's configured address; any other destination MUST be refused, and Dawa24 MUST never embed Stryve's page inside its own pages.
- **FR-018**: No buyer payment details (Stryve login, card, wallet) are ever entered on or passed through Dawa24.
- **FR-019**: An invoice MUST be marked paid only after Stryve confirms that this exact invoice (the Stryve invoice identifier Dawa24 received when creating it) is paid; the buyer's return to Dawa24 MUST only trigger a check. The amount is guaranteed when the invoice is created (FR-012, FR-047), because Stryve's status answer does not carry an amount; if Stryve ever returns an amount, a mismatch MUST block "paid" and alert the admin.
- **FR-020**: Dawa24 MUST check unpaid invoices: when the buyer returns, when the order is opened (at most once per minute per invoice), and in the background every 5 minutes for the first hour, hourly up to 2 days, then daily up to 90 days; and on demand by buyer, supplier or admin.
- **FR-021**: Background checks MUST stay within Stryve's request limits per supplier account and MUST leave room for buyer-initiated actions.
- **FR-022**: An order's payment status MUST reflect its shipments: "Paid" when all Stryve shipments are paid, "Partially paid" when some are.

**Buyer's Stryve number**

- **FR-023**: Dawa24 MUST find the buyer's Stryve mobile number automatically in this order: remembered number, branch phone, ordering user's phone; and use the first that Stryve confirms as a Stryve user.
- **FR-024**: If none is confirmed, the buyer MUST be asked for their Stryve mobile number; if that number is not a Stryve user, the buyer MUST be offered Stryve's sign-up link.
- **FR-025**: Stryve user lookups MUST be limited to the buyer's own numbers or numbers the buyer types, MUST be rate-limited per buyer, and their result MUST be visible only to that buyer.
- **FR-026**: The remembered number MUST belong to the buyer's branch and be changeable by the buyer.

**After acceptance**

- **FR-027**: When a shipment with an unpaid invoice is cancelled, rejected or failed, Dawa24 MUST cancel the invoice at Stryve and stop offering payment.
- **FR-028**: When a shipment with a paid invoice is cancelled, rejected or returned, Dawa24 MUST record "refund due" with the amount, notify buyer and supplier, and let the supplier mark it refunded with an optional reference.
- **FR-029**: Buyers MUST be able to report a refund as not received, which alerts the admin.

**Visibility**

- **FR-030**: Buyer and supplier order pages MUST show each Stryve shipment's payment status: not open yet, being prepared, awaiting payment, paid (with date), cancelled, refund due, refunded.
- **FR-031**: The ERP API order reads MUST include each shipment's Stryve payment status as an added field that leaves every existing field unchanged, and payment changes MUST make the order appear as changed.
- **FR-032**: Buyers and suppliers MUST be notified (in-app, bilingual) when: payment opens, payment is confirmed, an invoice is cancelled, a refund becomes due, a refund is marked done.

**Admin controls**

- **FR-033**: Admins MUST be able to switch Stryve on or off platform-wide; switching off stops new Stryve orders and invoices but keeps existing invoices payable and checked.
- **FR-034**: Admins MUST be able to suspend and lift Stryve for one supplier, with a reason shown to that supplier.
- **FR-035**: Admins MUST be able to list and filter all Stryve connections (without secrets) and all invoices, see refunds due and failed Stryve calls, and re-check an invoice.
- **FR-036**: Admins MUST NOT be able to view, export or reveal supplier credentials.

**Payment methods section**

- **FR-037**: The admin payment methods section MUST group methods into Manual and Integrated, with clear checkout and deposit availability for each.
- **FR-038**: Every change to a payment method MUST be audited with before and after values.
- **FR-039**: A payment method used by any order MUST be archived instead of deleted.
- **FR-040**: Checkout MUST offer and accept exactly the same set of methods, including the wallet, based on the admin's settings.
- **FR-041**: Delivery and courier instructions MUST treat a shipment as settled only when its payment is actually confirmed.
- **FR-042**: All messages in the payment methods section MUST be bilingual.

**Security and audit**

- **FR-043**: Every Stryve-related action (connect, replace, switch, disconnect, suspend, platform switch, invoice create, cancel, paid, refund marked, manual re-check) MUST be written to the audit log with actor, organization, time and outcome, and never secrets.
- **FR-044**: Every Stryve record MUST be visible only to the organizations it belongs to (the supplier and the buyer of that shipment) and to admins; cross-organization access MUST be proven impossible by tests.
- **FR-045**: Every Stryve page and action MUST work under Dawa24's existing content security policy without loosening it; the browser MUST never call Stryve directly, and all Stryve requests MUST come from the Dawa24 server.
- **FR-046**: All state-changing Stryve actions in the browser MUST be protected against cross-site request forgery, and all of them MUST be permission-checked on the server.
- **FR-047**: All money amounts MUST be exact (no rounding drift) from the shipment total to the invoice and to the reported paid amount.
- **FR-048**: When Stryve is unavailable, ordering, accepting and delivering MUST keep working, and the buyer MUST be able to choose other payment methods for new orders.
- **FR-049**: Connecting, replacing and disconnecting Stryve MUST require the user to confirm their identity again (current password, plus their second-factor code when enabled).
- **FR-050**: Replacing a connected Stryve account MUST take effect only after a 24-hour waiting period, during which any supplier manager can cancel it and new invoices keep going to the current account; every connection change MUST alert all supplier managers in-app and by email.
- **FR-051**: The buyer's mobile number MUST be checked with Stryve only after the buyer chooses to pay, MUST be stored only with the buyer, and MUST never be visible to the supplier.

#### Payment signals from Stryve (User Story 8)

- **FR-052**: Signed payment details on the buyer's return and in Stryve callbacks MUST be verified with the supplier's secret key before use, MUST include at least the amount, paid flag, supplier reference, transaction time and Stryve invoice reference among the signed fields, and MUST only trigger an immediate status check; they MUST NOT mark an invoice paid by themselves.
- **FR-053**: Each supplier MUST be able to create, copy and replace a private Dawa24 callback address for its Stryve portal; the address MUST identify only that supplier's connection, MUST be unguessable, and replacing it MUST stop the old one at once. Only users with the "manage payment integrations" permission can see or change it.
- **FR-054**: A callback or return whose signature is missing or wrong, whose reference belongs to another supplier, or whose amount differs from the invoice amount MUST change nothing, MUST reveal nothing, and MUST be visible to admins as a failed or suspicious signal (amount mismatches alert the admin).
- **FR-055**: Payment signal details (query values, callback bodies, signatures, invoice details) MUST never be written to logs or stored beyond the fields needed for the check; repeated deliveries MUST cause at most one check per invoice per minute.

### Key Entities

- **Stryve connection**: one per supplier organization. Status (active, switched off, suspended by admin, disconnected), encrypted credentials, masked client ID, connected by, connected at, last success, last failure, suspension reason.
- **Stryve invoice**: one per accepted shipment paid with Stryve. Belongs to the supplier and the buyer of that shipment. Dawa24 reference, Stryve invoice ID, amount, status (preparing, awaiting payment, paid, cancelled, refund due, refunded), created, paid, last checked, next check, connection used, failure count.
- **Buyer Stryve number**: one per buyer branch. The confirmed Stryve mobile number, how it was found (branch, user, typed), when it was confirmed.
- **Refund due**: belongs to a Stryve invoice. Amount, reason, created, marked refunded by and at, reference, buyer "not received" report.
- **Payment method** (existing, extended): kind (manual or integrated), availability for checkout and deposits, archived flag.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: A supplier with a Stryve account connects it in under 3 minutes.
- **SC-002**: A buyer with a Stryve account pays an accepted shipment in under 1 minute of Dawa24-side steps (excluding time spent on Stryve's page).
- **SC-003**: 95% of paid invoices show "Paid" on Dawa24 within 1 minute of the buyer returning or opening the order. If the buyer never returns, 100% show "Paid" within 10 minutes when paid in the first hour after the invoice opens, within 70 minutes when paid up to 2 days after, and within 25 hours after that (the background schedule in FR-020); any user can shorten this with "Check now".
- **SC-004**: Zero occurrences of supplier credentials or Stryve tokens in any page, API response, export, notification, audit entry or log, verified by automated tests that search all outputs for known test secrets.
- **SC-005**: Zero invoices marked paid without a Stryve "paid" confirmation for that exact invoice, and zero invoices created for an amount different from the accepted shipment total, verified by tests that forge return visits, return answers for another invoice, and compare created amounts to shipment totals.
- **SC-006**: Zero cross-organization reads of Stryve connections, invoices or buyer numbers, verified by isolation tests for every Stryve record type.
- **SC-007**: Zero content security policy violations and zero policy loosening across all Stryve pages, verified in a real browser.
- **SC-008**: With Stryve unavailable, 100% of orders using other methods still complete, and accepting Stryve shipments still succeeds.
- **SC-009**: Every accepted Stryve shipment has exactly one invoice, verified under concurrent acceptance.
- **SC-010**: Every admin and supplier Stryve action appears in the audit log.
- **SC-011**: For suppliers with the callback set up, 95% of paid invoices show "Paid" within 1 minute of payment even when the buyer never returns; zero invoices change state from a forged, foreign or unsigned callback or return, verified by tests.

## Assumptions

- Stryve's integration (version 1.1, shared by Stryve) is the contract: get a token with the supplier's client credentials; create, check and cancel invoices; check whether a mobile number is a Stryve user; get a sign-up link. Stryve's PDF guide (v1.1) adds: signatures are base64(HMAC-SHA256) of `name=value` pairs joined by commas in `signed_field_names` order, keyed with the supplier's "Secret Key"; the buyer returns with signed payment details; and an optional callback is sent to one address per supplier account. Stryve offers no refund through the integration.
- The open questions for Stryve (exact staging and production addresses, which key signs requests and the exact signed string, whether a payment link stays valid until paid or cancelled, whether a marketplace may use each supplier's credentials, uniqueness of the supplier reference, and fees) are answered before go-live. Until then the feature runs only against Stryve's test environment.
- If a Stryve payment link can expire, the "Pay with Stryve" action asks Stryve for a fresh link for the same invoice instead of reusing an old one.
- **The invoice amount is the shipment's full accepted total, including that supplier's shipping fee**, because the buyer owes the supplier the whole shipment. (This differs on purpose from the Dawa24 wallet, which charges goods only.)
- Fees Stryve charges are between Stryve and the supplier; Dawa24 does not show or deduct them.
- A supplier buying from another supplier is a buyer for that order and uses all buyer flows.
- The supplier connection is per supplier organization, not per branch.
- Existing roles get the new permissions by default: supplier owners and admins can manage the Stryve connection; buyer users who can place orders can pay; platform admins with payment settings permission can use the admin controls.
- Invoice and refund records are kept as long as orders are kept; credentials are destroyed when a supplier disconnects and has no open invoices.
- Out of scope: Dawa24 collecting money itself, splitting payments between supplier and Dawa24 (commissions), refunds through Stryve, Stryve as a wallet deposit method, and paying Dawa24 billing invoices with Stryve.

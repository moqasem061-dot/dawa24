# Contract: What Stryve sends to Dawa24 (inbound signals)

Source: Stryve PDF guide "Suppliers Payment Integration v1.1". Design: research R19.
Both signals only trigger an immediate status check. They never set `paid` themselves.

## Signature check (shared)

```
data      = join(",", for f in signed_field_names: f + "=" + value[f])
expected  = base64(HMAC-SHA256(key = connection secret key, data))
valid     = constant_time_equal(expected, signature)
            AND signed_field_names ⊇ {amount, paid, supplier_reference, transaction_time}
            AND signed_field_names contains stryve_reference OR stryve_invoice_id
```
Keys tried: current version; plus the previous version for 24 h after a replace.
`signed_field_names` arrives URL-encoded on the return link (commas as `%2C`); decode once.

## 1. Buyer return (GET)

`GET /payments/stryve/return/{token}?success=1&amount=150000&paid=1&transaction_time=20230820144312&supplier_reference=D24-...&stryve_invoice_id=...&signed_field_names=...&signature=...`

| Case | Effect |
|---|---|
| token unknown/foreign | neutral page (unchanged from ui-routes) |
| signature valid, reference = token's invoice | immediate check, 303 to order page |
| signature valid, amount ≠ invoice amount | admin alert, invoice flagged `amount_review`, check runs but cannot set paid until an admin clears the flag |
| signature missing/invalid | normal check anyway, `bad_signal` counted, 303 to order page |

Logs: path redacted and **query string dropped**. Response header `Referrer-Policy: no-referrer`.

## 2. Callback (server to server)

`POST /webhooks/stryve/{callback_token}`, form or JSON, fields: `success`, `amount`,
`paid`, `transaction_time`, `supplier_reference`, `invoice` (object, ignored except its
id), `signed_field_names`, `signature`.

| Case | Response | Effect |
|---|---|---|
| unknown token | 400 `{"ok":false}` | counted per IP |
| bad/missing signature or weak field list | 400 `{"ok":false}` | `callback_receipts` row, signature_ok=false |
| reference not one of this connection's invoices | 200 `{"ok":true}` | receipt row, outcome `unknown_reference`, nothing else |
| valid, amount mismatch | 200 `{"ok":true}` | admin alert, `amount_review` flag, check enqueued |
| valid | 200 `{"ok":true}` | check enqueued (60 s cooldown) |
| over rate limit (120/min token, 300/min IP) | 429 | none |
| body > 64 KB | 413 | none |

No session, no CSRF token (path-prefix exemption for `/webhooks/stryve/` only), no
cookies set, no redirect. Raw body never stored or logged. Path redacted in logs.

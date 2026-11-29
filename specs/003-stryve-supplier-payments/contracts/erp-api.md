# Contract: ERP API addition (additive)

Applies to every order object returned by:
`GET /erp/v1/orders/sales`, `GET /erp/v1/orders/sales/{orderNumber}`,
`GET /erp/v1/orders/purchase`, `GET /erp/v1/orders/purchase/{orderNumber}`,
and the `POST /erp/v1/orders/purchase` reply.

A new field `payment` is appended **after all existing fields** (field order is part of
the wire contract). Existing fields and their order do not change.

```json
"payment": {
  "provider": "stryve",
  "status": "awaiting_payment",
  "amount": "4250.00",
  "invoiceRef": "D24-100245-1",
  "paidAt": null,
  "refund": null
}
```

- `payment` is `null` when the shipment is not paid with Stryve.
- `status`: `not_open` | `preparing` | `awaiting_payment` | `paid` | `cancelled` |
  `refund_due` | `refunded`.
- `amount`: decimal string, two places.
- `refund`: `null` or `{"amount":"4250.00","status":"due|refunded|disputed"}`.
- Sales reads (supplier) and purchase reads (buyer) both see it; the buyer's Stryve mobile
  number is never included.
- A change of `payment.status` makes the order appear under `state=changed` until
  acknowledged again.

The OpenAPI document, the docs page (`/documentation`) and the Postman collection are
updated in the same change.

## Multi-supplier purchase orders — owner decision 2026-11-29

The final `payment` field on purchase orders is an aggregate with `provider`, `status`, exact decimal-string `amount`, null `invoiceRef`, `paidAt` (latest paid timestamp only when all included shipments are paid), `refund`, and a `shipments` array. Each shipment entry contains `shipmentNumber` followed by the individual payment fields shown above. The array follows shipment-id order. Only shipments whose effective method is Stryve are included; an order with none returns `payment:null`. Sales keep the single-payment shape without `shipments`.

Aggregate amount sums the listed snapshot amounts, including cancelled entries for history. Aggregate status excludes cancelled entries when deriving paid/partially_paid/partially_refunded/refunded; before settlement its precedence is needs_connection, preparing, not_open, awaiting_payment. All cancelled gives cancelled. Individual statuses also include needs_connection. Aggregate refunds sum the included refunds; disputed takes precedence over due, then refunded. Existing order fields and their order remain intact.

OpenAPI canonical and embedded files now include the payment schemas and preserve the pre-existing smart-orders endpoint (the canonical copy had lagged the embedded one). The documentation page and generated Postman replies append payment:null to non-Stryve examples.

# cloudslash-plugin-stripe

Read-only CloudSlash payment processing fee scanner for Stripe (Apache-2.0).

## Zero-PII Guarantee

This plugin **never** reads, logs, stores, or emits customer IDs, emails,
cardholder names, PANs, charge IDs, or transaction descriptions. It only
aggregates numeric totals from `GET /v1/balance_transactions` by `(type, currency)`
and `fee_details[].type`.

## Discovered Resources & Findings

- **Fee buckets** (`crn:devi:stripe:global:fees:fee-bucket:<account>:<type>-<currency>`) — aggregated gross volume, total fee, transaction count, effective fee rate, and fee breakdown by `fee_details[].type`
  - USD fee buckets report real `Cost` equal to the monthly-normalized USD fees derived from the Stripe API
  - Non-USD fee buckets report `Cost: 0` (`cost_known: false`) with exact native amounts in properties (no fabricated FX conversions)
- **Waste / anomaly findings**:
  - Dispute / adjustment fees > 0 (`risk_score: 80`)
  - Charge/payment buckets whose effective processing fee exceeds `3.5%` of gross volume (`risk_score: 60`)

## Configuration

| Environment Variable | Required | Description |
|---|---|---|
| `STRIPE_API_KEY` | Yes | Restricted read-only key (`rak_...`) |
| `STRIPE_ACCOUNT_ID` | No | Account namespace (auto-detected via `GET /v1/account` if readable, else `stripe-account`) |
| `STRIPE_LOOKBACK_DAYS` | No | Aggregation window in days (default: `30`) |
| `STRIPE_API_BASE_URL` | No | Override API base URL (default: `https://api.stripe.com`) |

Recommended restricted key permissions:
- **Balance**: Read (`GET /v1/balance` for `PreflightCheck`)
- **Balance transactions**: Read (`GET /v1/balance_transactions`)

API reference: https://docs.stripe.com/api/balance_transactions

## Safety

Strictly read-only. `ApplyQuarantine` returns `Success: false` and `CheckReversibility` returns `Safe: false`.

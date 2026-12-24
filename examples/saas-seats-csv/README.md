# SaaS Seats CSV Example Plugin

A read-only, zero-dependency Python script plugin that reads any exported SaaS seat/licensing CSV and flags inactive or never-used seats along with the exact monthly license cost recorded in the CSV.

## Environment Variables

| Variable | Required | Default | Description |
| :--- | :--- | :--- | :--- |
| `CLOUDSLASH_CSV_PATH` | Yes | — | Path to the SaaS licensing CSV file (also accepts `CLOUDSLASH_FIXTURE_PATH`) |
| `CLOUDSLASH_INACTIVE_DAYS` | No | `30` | Flag seats inactive for at least this many days |
| `CLOUDSLASH_AS_OF` | No | today | Reference date (`YYYY-MM-DD`) for deterministic evaluations / CI |
| `CLOUDSLASH_ACCOUNT` | No | `csv-import` | Account/organization label in output JSON |

## Permissions Needed

Local read access to the exported CSV file only. No API keys or network access required.

## Expected CSV Columns

Flexible header matching (case-insensitive):

- Vendor: `vendor`, `app`, `saas`, `service`, or `product`
- User: `user`, `email`, `member`, or `assignee`
- Seat type (optional): `seat_type`, `plan`, `tier`, `license`, or `role`
- Status (optional): `status` or `state` (`deactivated`/`removed`/`archived`/`disabled`/`revoked` rows are skipped)
- Department (optional): `department`, `team`, or `cost_center`
- Last active date (optional): `last_active_at`, `last_active`, `last_login`, or `last_seen` (blank = never used)
- Monthly cost (optional): `monthly_cost`, `cost_monthly`, `cost_usd`, or `price_monthly` (blank = `0`, never fabricated)

Comment lines beginning with `#` are ignored.

## Run with Fixture (Offline)

```bash
CLOUDSLASH_CSV_PATH=examples/saas-seats-csv/fixture.csv \
CLOUDSLASH_AS_OF=2026-12-01 \
CLOUDSLASH_INACTIVE_DAYS=30 \
  python3 examples/saas-seats-csv/scan.py | jq .
```

## Run Live

```bash
export CLOUDSLASH_CSV_PATH="/path/to/saas-seats-export.csv"
export CLOUDSLASH_INACTIVE_DAYS="45"
python3 examples/saas-seats-csv/scan.py | jq .
```

## What Waste & Cost It Surfaces

- Active SaaS seats unused for `>= CLOUDSLASH_INACTIVE_DAYS` days.
- Provisioned active seats with no recorded `last_active_at` timestamp.
- Exact monthly license cost from the CSV (`0` when the CSV leaves cost blank).

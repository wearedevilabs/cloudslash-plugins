# Anthropic Usage Example Plugin

A read-only, zero-dependency Python script plugin that reads spend per workspace and model from the [Anthropic Cost Report Admin API](https://docs.anthropic.com/en/api/usage-cost-api) (`GET /v1/organizations/cost_report`) and emits CloudSlash discovery JSON.

## Environment Variables

| Variable | Required | Default | Description |
| :--- | :--- | :--- | :--- |
| `CLOUDSLASH_ANTHROPIC_ADMIN_KEY` | Live mode | — | Anthropic Admin API key (`sk-ant-admin...`) |
| `CLOUDSLASH_ANTHROPIC_ORG_ID` | No | `anthropic-org` | Friendly identifier used for `account` in output JSON |
| `CLOUDSLASH_LOOKBACK_DAYS` | No | `30` | Days of spend to query and normalize to a 30-day monthly rate |
| `CLOUDSLASH_ANTHROPIC_BASE_URL` | No | `https://api.anthropic.com` | Override base URL for proxies/gateways |
| `CLOUDSLASH_FIXTURE_PATH` | No | — | Path to a local JSON fixture for offline runs / CI |

## Permissions Needed

Create a **read-only Admin API key** in the Anthropic Console (Organization settings → Admin keys). This plugin sends only `GET` requests.

## Run with Fixture (Offline)

```bash
CLOUDSLASH_FIXTURE_PATH=examples/anthropic-usage/fixture.json \
  python3 examples/anthropic-usage/scan.py | jq .
```

## Run Live

```bash
export CLOUDSLASH_ANTHROPIC_ADMIN_KEY="sk-ant-admin-..."
python3 examples/anthropic-usage/scan.py | jq .
```

## What Waste & Cost It Surfaces

- Monthly USD spend grouped by `workspace_id` and `model`/description (converting Anthropic's minor-unit cent strings to USD).
- Idle or runaway evaluation/sandbox workspaces consuming tokens.
- Missing or non-USD amounts are reported as `cost_monthly: 0` (never fabricated).

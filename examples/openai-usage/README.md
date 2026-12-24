# OpenAI Usage Example Plugin

A read-only, zero-dependency Python script plugin that reads spend per project and line item from the [OpenAI Organization Costs API](https://platform.openai.com/docs/api-reference/usage) (`GET /v1/organization/costs`) and emits CloudSlash discovery JSON.

## Environment Variables

| Variable | Required | Default | Description |
| :--- | :--- | :--- | :--- |
| `CLOUDSLASH_OPENAI_ADMIN_KEY` | Live mode | — | OpenAI Admin API key (`sk-admin-...`) |
| `CLOUDSLASH_OPENAI_ORG_ID` | No | auto-detected | Optional `OpenAI-Organization` header value |
| `CLOUDSLASH_LOOKBACK_DAYS` | No | `30` | Days of spend to query and normalize to a 30-day monthly rate |
| `CLOUDSLASH_OPENAI_BASE_URL` | No | `https://api.openai.com` | Override base URL for enterprise proxies |
| `CLOUDSLASH_FIXTURE_PATH` | No | — | Path to a local JSON fixture for offline runs / CI |

## Permissions Needed

Create a **read-only Admin API key** scoped to organization usage/costs (`api.usage.read`). This plugin never performs mutations.

## Run with Fixture (Offline)

```bash
CLOUDSLASH_FIXTURE_PATH=examples/openai-usage/fixture.json \
  python3 examples/openai-usage/scan.py | jq .
```

## Run Live

```bash
export CLOUDSLASH_OPENAI_ADMIN_KEY="sk-admin-..."
python3 examples/openai-usage/scan.py | jq .
```

## What Waste & Cost It Surfaces

- Monthly USD spend broken down by `project_id` and `line_item` (model/token category).
- Forgotten staging/sandbox projects still accruing token charges.
- Missing or non-USD amounts are emitted honestly as `cost_monthly: 0` (never fabricated).

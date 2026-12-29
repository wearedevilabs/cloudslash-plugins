# cloudslash-plugin-vercel

Read-only CloudSlash discovery plugin for Vercel (Apache-2.0).

## Discovered Resources

- **Projects** (`GET /v9/projects`) — flags projects inactive longer than `VERCEL_STALE_DAYS` (default `90`)
- **Preview deployments** (`GET /v6/deployments?target=preview&limit=100`) — flags stale previews older than `VERCEL_STALE_DAYS` and errored deployments (`state == "ERROR"`)
- **Domains** (`GET /v5/domains`) — flags unverified domains (`verified == false`)
- **Team seat summary** (`GET /v2/teams/{teamId}/members`) — when `VERCEL_TEAM_ID` is set, emits a single aggregated `team-seat-summary` resource with member count only (no member emails or PII)

All resources report `Cost: 0` (`cost_known: false`) because Vercel's REST API does not expose per-resource contracted pricing.

## Configuration

| Environment Variable | Required | Description |
|---|---|---|
| `VERCEL_TOKEN` | Yes | Read-only Vercel access token |
| `VERCEL_TEAM_ID` | No | Optional team ID (`team_...`) scope |
| `VERCEL_STALE_DAYS` | No | Inactivity threshold in days (default: `90`) |
| `VERCEL_API_BASE_URL` | No | Override API base URL (default: `https://api.vercel.com`) |

API reference: https://vercel.com/docs/rest-api

## Safety

Strictly read-only. `ApplyQuarantine` returns `Success: false` and `CheckReversibility` returns `Safe: false`.

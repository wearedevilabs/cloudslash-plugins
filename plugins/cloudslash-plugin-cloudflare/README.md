# cloudslash-plugin-cloudflare

Read-only CloudSlash discovery plugin for Cloudflare (Apache-2.0).

## Discovered Resources

- **Zones** (`GET /zones`) — flags `pending` and `paused` zones as hygiene findings
- **Workers scripts** (`GET /accounts/{id}/workers/scripts`)
- **Pages projects** (`GET /accounts/{id}/pages/projects`)
- **R2 buckets** (`GET /accounts/{id}/r2/buckets`)
- **KV namespaces** (`GET /accounts/{id}/storage/kv/namespaces`)
- **Cloudflare Tunnels** (`GET /accounts/{id}/cfd_tunnel?is_deleted=false`) — flags `inactive` and `down` tunnels
- **Load Balancer pools** (`GET /accounts/{id}/load_balancers/pools`) — skipped with a note if the account lacks the Load Balancing entitlement (`403`)

All resources report `Cost: 0` (`cost_known: false`) because Cloudflare's REST API does not expose contracted billing rates.

## Configuration

| Environment Variable | Required | Description |
|---|---|---|
| `CLOUDFLARE_API_TOKEN` | Yes | Scoped read-only API token |
| `CLOUDFLARE_ACCOUNT_ID` | Recommended | Account ID (required for account-scoped resources) |
| `CLOUDFLARE_API_BASE_URL` | No | Override API base URL (default: `https://api.cloudflare.com/client/v4`) |

Minimal API token scopes (read-only):
- **Zone**: Read
- **Account Settings**: Read
- **Workers Scripts**: Read
- **Cloudflare Pages**: Read
- **Workers R2 Storage**: Read
- **Workers KV Storage**: Read
- **Cloudflare Tunnel**: Read
- **Load Balancers**: Read (optional)

API reference: https://developers.cloudflare.com/api/

## Safety

Strictly read-only. `ApplyQuarantine` returns `Success: false` and `CheckReversibility` returns `Safe: false`.

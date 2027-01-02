# GitHub Actions Example Plugin

A read-only, zero-dependency Python script plugin that inspects GitHub Actions billing minutes and flags offline or idle self-hosted runners for an organization.

## Environment Variables

| Variable | Required | Default | Description |
| :--- | :--- | :--- | :--- |
| `CLOUDSLASH_GITHUB_TOKEN` | Live mode | — | GitHub token with org read/billing scopes |
| `CLOUDSLASH_GITHUB_ORG` | Live mode | — | GitHub organization login |
| `CLOUDSLASH_GITHUB_API_URL` | No | `https://api.github.com` | Override for GitHub Enterprise Server |
| `CLOUDSLASH_FIXTURE_PATH` | No | — | Path to a local JSON fixture for offline runs / CI |

## Permissions Needed

- **Self-hosted runners:** Fine-grained PAT with Organization permission **Self-hosted runners: Read**, or classic PAT with `admin:org` (read).
- **Actions billing:** Organization billing read permission (`admin:org` / billing reader). If the billing endpoint returns `403`, `404`, or `410` (for example on plans using newer billing APIs or tokens without billing scope), the plugin logs a warning to `stderr` and continues reporting runners.

## Run with Fixture (Offline)

```bash
CLOUDSLASH_FIXTURE_PATH=examples/github-actions/fixture.json \
  python3 examples/github-actions/scan.py | jq .
```

## Run Live

```bash
export CLOUDSLASH_GITHUB_TOKEN="ghp_..."
export CLOUDSLASH_GITHUB_ORG="your-org"
python3 examples/github-actions/scan.py | jq .
```

## What Waste & Cost It Surfaces

- Organization Actions minute totals, included minutes, paid minutes, and OS breakdown (`UBUNTU`, `MACOS`, `WINDOWS`).
- Offline (`stale: true`) and idle (`busy: false`) self-hosted runners.
- Because the GitHub Actions billing endpoint reports minutes rather than contracted dollar rates (and self-hosted runner compute is billed elsewhere), `cost_monthly` defaults to `0` unless explicit cost data is present — never fabricated.

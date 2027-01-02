# Idle GPUs Example Plugin

A read-only, zero-dependency Python script plugin that calls `nvidia-smi` on a host and flags GPUs whose utilization falls below a configured threshold.

## Environment Variables

| Variable | Required | Default | Description |
| :--- | :--- | :--- | :--- |
| `CLOUDSLASH_MIN_UTIL_PCT` | No | `10` | Flag GPUs with `utilization.gpu` strictly below this percentage |
| `CLOUDSLASH_GPU_HOURLY_COST` | No | `0` | Optional hourly USD rate per GPU; when unset or `0`, `cost_monthly` is `0` |
| `CLOUDSLASH_HOST` | No | hostname | Override host identifier used as `account` |
| `CLOUDSLASH_FIXTURE_PATH` | No | — | Path to a local JSON fixture for offline runs / CI without `nvidia-smi` |

## Permissions Needed

Local execution access to `nvidia-smi` (standard NVIDIA driver CLI, read-only query). No elevated privileges or cloud credentials required.

## Run with Fixture (Offline)

```bash
# Default cost_monthly: 0 (no fabricated pricing)
CLOUDSLASH_FIXTURE_PATH=examples/idle-gpus/fixture.json \
  python3 examples/idle-gpus/scan.py | jq .

# With your real hourly GPU rate (e.g. $3.67/hr * 730h/mo)
CLOUDSLASH_FIXTURE_PATH=examples/idle-gpus/fixture.json \
CLOUDSLASH_GPU_HOURLY_COST=3.67 \
  python3 examples/idle-gpus/scan.py | jq .
```

## Run Live

```bash
CLOUDSLASH_MIN_UTIL_PCT=15 \
CLOUDSLASH_GPU_HOURLY_COST=0 \
  python3 examples/idle-gpus/scan.py | jq .
```

## What Waste & Cost It Surfaces

- Idle or underutilized GPUs (with memory usage, power draw, and temperature).
- Reports `cost_monthly: 0` unless you explicitly supply `CLOUDSLASH_GPU_HOURLY_COST` (never fabricated).

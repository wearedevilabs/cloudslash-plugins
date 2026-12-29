#!/usr/bin/env python3
"""Local NVIDIA GPU utilization scanner using nvidia-smi (stdlib only).

Flags GPUs whose utilization is below CLOUDSLASH_MIN_UTIL_PCT (default: 10).
Optional CLOUDSLASH_GPU_HOURLY_COST computes monthly cost (hourly * 730);
when unset or 0, cost_monthly is reported as 0 (never fabricated).
Supports offline testing via CLOUDSLASH_FIXTURE_PATH.
"""

import csv
import io
import json
import os
import socket
import subprocess
import sys
from typing import Any

HOURS_PER_MONTH = 730.0
QUERY_FIELDS = (
    "index",
    "uuid",
    "name",
    "utilization.gpu",
    "utilization.memory",
    "memory.used",
    "memory.total",
    "power.draw",
    "temperature.gpu",
)


def to_float(value: Any) -> float | None:
    if value is None:
        return None
    text = str(value).strip()
    if not text or text.upper() in ("N/A", "[NOT SUPPORTED]", "[N/A]"):
        return None
    try:
        return float(text)
    except ValueError:
        return None


def fetch_live_gpus() -> dict[str, Any]:
    cmd = [
        "nvidia-smi",
        f"--query-gpu={','.join(QUERY_FIELDS)}",
        "--format=csv,noheader,nounits",
    ]
    try:
        proc = subprocess.run(cmd, capture_output=True, text=True, timeout=15, check=True)
    except FileNotFoundError as exc:
        raise RuntimeError("nvidia-smi not found on PATH (set CLOUDSLASH_FIXTURE_PATH for offline mode)") from exc
    except subprocess.CalledProcessError as exc:
        raise RuntimeError(f"nvidia-smi failed: {(exc.stderr or exc.stdout).strip()}") from exc

    gpus: list[dict[str, Any]] = []
    reader = csv.reader(io.StringIO(proc.stdout))
    for parts in reader:
        if len(parts) < 7:
            continue
        gpus.append(
            {
                "index": parts[0].strip(),
                "uuid": parts[1].strip(),
                "name": parts[2].strip(),
                "utilization_gpu_pct": to_float(parts[3]),
                "utilization_memory_pct": to_float(parts[4]),
                "memory_used_mib": to_float(parts[5]),
                "memory_total_mib": to_float(parts[6]),
                "power_draw_w": to_float(parts[7]) if len(parts) > 7 else None,
                "temperature_c": to_float(parts[8]) if len(parts) > 8 else None,
            }
        )
    return {"host": socket.gethostname(), "gpus": gpus}


def build_output(payload: dict[str, Any], min_util_pct: float, hourly_cost: float) -> dict[str, Any]:
    host = (
        os.environ.get("CLOUDSLASH_HOST", "").strip()
        or str(payload.get("host") or socket.gethostname())
    )
    monthly_cost = round(hourly_cost * HOURS_PER_MONTH, 2) if hourly_cost > 0 else 0.0
    resources: list[dict[str, Any]] = []

    for gpu in payload.get("gpus") or []:
        if not isinstance(gpu, dict):
            continue
        util_pct = to_float(gpu.get("utilization_gpu_pct"))
        if util_pct is None or util_pct >= min_util_pct:
            continue
        gpu_id = str(gpu.get("uuid") or f"{host}-gpu-{gpu.get('index', '0')}")
        gpu_name = str(gpu.get("name") or "unknown-gpu")
        resources.append(
            {
                "id": gpu_id,
                "type": "gpu",
                "service": "nvidia-smi",
                "region": "local",
                "cost_monthly": monthly_cost,
                "is_waste": True,
                "waste_reason": f"GPU utilization {util_pct}% is below threshold {min_util_pct}%",
                "risk_score": 75,
                "suggested_action": "Stop or downsize idle GPU allocation",
                "projected_savings_usd": monthly_cost,
                "tags": {
                    "host": host,
                    "model": gpu_name,
                    "index": str(gpu.get("index", "")),
                },
                "properties": {
                    "host": host,
                    "index": gpu.get("index"),
                    "name": gpu_name,
                    "utilization_gpu_pct": util_pct,
                    "utilization_memory_pct": to_float(gpu.get("utilization_memory_pct")),
                    "memory_used_mib": to_float(gpu.get("memory_used_mib")),
                    "memory_total_mib": to_float(gpu.get("memory_total_mib")),
                    "power_draw_w": to_float(gpu.get("power_draw_w")),
                    "temperature_c": to_float(gpu.get("temperature_c")),
                    "min_util_pct_threshold": min_util_pct,
                    "cost_note": (
                        f"derived from CLOUDSLASH_GPU_HOURLY_COST={hourly_cost} * {int(HOURS_PER_MONTH)}h"
                        if hourly_cost > 0
                        else "unknown (set CLOUDSLASH_GPU_HOURLY_COST to calculate monthly cost)"
                    ),
                },
            }
        )

    return {"provider": "gpu", "account": host, "resources": resources}


def main() -> int:
    try:
        min_util_pct = float(os.environ.get("CLOUDSLASH_MIN_UTIL_PCT", "10"))
        hourly_cost = float(os.environ.get("CLOUDSLASH_GPU_HOURLY_COST", "0"))
        if hourly_cost < 0:
            raise ValueError("CLOUDSLASH_GPU_HOURLY_COST must be >= 0")
    except ValueError as exc:
        print(f"error: invalid numeric configuration: {exc}", file=sys.stderr)
        return 1

    fixture_path = os.environ.get("CLOUDSLASH_FIXTURE_PATH", "").strip()
    try:
        if fixture_path:
            with open(fixture_path, "r", encoding="utf-8") as fh:
                payload = json.load(fh)
        else:
            payload = fetch_live_gpus()
    except Exception as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1

    print(json.dumps(build_output(payload, min_util_pct, hourly_cost), indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

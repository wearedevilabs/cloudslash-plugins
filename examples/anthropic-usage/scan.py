#!/usr/bin/env python3
"""Anthropic organization cost report API scanner (stdlib only).

Reads spend per workspace and model/description from
GET /v1/organizations/cost_report, or from a local JSON fixture when
CLOUDSLASH_FIXTURE_PATH is set.
"""

import datetime
import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request
from typing import Any


def fetch_live_costs(base_url: str, admin_key: str, lookback_days: int) -> dict[str, Any]:
    now = datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0)
    start = now - datetime.timedelta(days=lookback_days)
    buckets: list[dict[str, Any]] = []
    page: str | None = None
    seen_pages: set[str] = set()

    for _ in range(100):
        params: list[tuple[str, str]] = [
            ("starting_at", start.strftime("%Y-%m-%dT%H:%M:%SZ")),
            ("ending_at", now.strftime("%Y-%m-%dT%H:%M:%SZ")),
            ("bucket_width", "1d"),
            ("group_by[]", "workspace_id"),
            ("group_by[]", "description"),
        ]
        if page:
            params.append(("page", page))
        url = f"{base_url.rstrip('/')}/v1/organizations/cost_report?{urllib.parse.urlencode(params)}"
        headers = {
            "x-api-key": admin_key,
            "anthropic-version": "2023-06-01",
            "Accept": "application/json",
            "User-Agent": "cloudslash-plugin-anthropic-usage/0.1.0",
        }
        req = urllib.request.Request(url, headers=headers, method="GET")
        try:
            with urllib.request.urlopen(req, timeout=30) as resp:
                payload = json.loads(resp.read().decode("utf-8"))
        except urllib.error.HTTPError as exc:
            body = exc.read().decode("utf-8", errors="replace")[:300]
            raise RuntimeError(f"Anthropic cost report API returned HTTP {exc.code}: {body}") from exc
        except urllib.error.URLError as exc:
            raise RuntimeError(f"Anthropic cost report API request failed: {exc.reason}") from exc

        buckets.extend(payload.get("data", []))
        if not payload.get("has_more"):
            break
        next_page = payload.get("next_page")
        if not next_page or next_page in seen_pages:
            raise RuntimeError("Anthropic cost report API pagination cycle or missing next_page")
        seen_pages.add(str(next_page))
        page = str(next_page)

    org_id = os.environ.get("CLOUDSLASH_ANTHROPIC_ORG_ID", "").strip() or "anthropic-org"
    return {"organization_id": org_id, "lookback_days": lookback_days, "data": buckets}


def parse_usd_cents(raw_amount: Any) -> float | None:
    if raw_amount is None or raw_amount == "":
        return None
    try:
        # Anthropic cost_report encodes amount as a decimal string in cents (minor units).
        cents = float(raw_amount)
    except (TypeError, ValueError):
        return None
    if cents < 0:
        return None
    return cents / 100.0


def aggregate_costs(payload: dict[str, Any], default_lookback_days: int) -> dict[str, Any]:
    org_id = str(payload.get("organization_id") or os.environ.get("CLOUDSLASH_ANTHROPIC_ORG_ID") or "anthropic-org")
    lookback_days = int(payload.get("lookback_days") or default_lookback_days)
    if lookback_days <= 0:
        lookback_days = 30

    grouped: dict[tuple[str, str], dict[str, Any]] = {}
    for bucket in payload.get("data", []):
        for result in bucket.get("results", []):
            workspace_id = str(result.get("workspace_id") or "default")
            model = str(result.get("model") or "").strip()
            description = str(result.get("description") or "").strip()
            item_label = model or description or "unspecified"
            currency = str(result.get("currency") or "USD").upper()
            cost_usd = parse_usd_cents(result.get("amount"))

            key = (workspace_id, item_label)
            entry = grouped.setdefault(
                key,
                {
                    "workspace_id": workspace_id,
                    "model": model,
                    "description": description or item_label,
                    "currency": currency,
                    "period_cost_usd": 0.0,
                    "has_cost": False,
                    "bucket_count": 0,
                },
            )
            entry["bucket_count"] += 1
            if cost_usd is not None:
                entry["period_cost_usd"] += cost_usd
                entry["has_cost"] = True

    resources: list[dict[str, Any]] = []
    for (workspace_id, item_label), entry in sorted(grouped.items()):
        monthly_cost = 0.0
        if entry["has_cost"] and entry["currency"] == "USD":
            monthly_cost = round(entry["period_cost_usd"] * (30.0 / lookback_days), 4)
        safe_item = "".join(ch if ch.isalnum() or ch in "-_." else "_" for ch in item_label.lower())
        resources.append(
            {
                "id": f"{workspace_id}/{safe_item}",
                "type": "model-usage",
                "service": "anthropic-api",
                "region": "global",
                "cost_monthly": monthly_cost,
                "tags": {
                    "workspace_id": workspace_id,
                    "model": entry["model"] or item_label,
                },
                "properties": {
                    "workspace_id": workspace_id,
                    "model": entry["model"] or None,
                    "description": entry["description"],
                    "currency": entry["currency"],
                    "period_cost_usd": round(entry["period_cost_usd"], 4) if entry["has_cost"] else None,
                    "lookback_days": lookback_days,
                    "bucket_count": entry["bucket_count"],
                },
            }
        )

    return {"provider": "anthropic", "account": org_id, "resources": resources}


def main() -> int:
    fixture_path = os.environ.get("CLOUDSLASH_FIXTURE_PATH", "").strip()
    try:
        lookback_days = int(os.environ.get("CLOUDSLASH_LOOKBACK_DAYS", "30"))
    except ValueError:
        print("error: CLOUDSLASH_LOOKBACK_DAYS must be an integer", file=sys.stderr)
        return 1

    try:
        if fixture_path:
            with open(fixture_path, "r", encoding="utf-8") as fh:
                payload = json.load(fh)
        else:
            admin_key = os.environ.get("CLOUDSLASH_ANTHROPIC_ADMIN_KEY", "").strip()
            if not admin_key:
                print(
                    "error: set CLOUDSLASH_ANTHROPIC_ADMIN_KEY (or CLOUDSLASH_FIXTURE_PATH for offline mode)",
                    file=sys.stderr,
                )
                return 1
            base_url = os.environ.get("CLOUDSLASH_ANTHROPIC_BASE_URL", "https://api.anthropic.com")
            payload = fetch_live_costs(base_url, admin_key, lookback_days)
    except Exception as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1

    print(json.dumps(aggregate_costs(payload, lookback_days), indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

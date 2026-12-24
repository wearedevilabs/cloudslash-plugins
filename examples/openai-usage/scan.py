#!/usr/bin/env python3
"""OpenAI organization costs API scanner (stdlib only).

Reads spend per project and line item from GET /v1/organization/costs, or from
a local JSON fixture when CLOUDSLASH_FIXTURE_PATH is set.
"""

import json
import os
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from typing import Any


def fetch_live_costs(base_url: str, admin_key: str, org_id: str, lookback_days: int) -> dict[str, Any]:
    start_time = int(time.time()) - (lookback_days * 86400)
    buckets: list[dict[str, Any]] = []
    page: str | None = None
    seen_pages: set[str] = set()
    detected_org = org_id

    for _ in range(100):
        params: list[tuple[str, str]] = [
            ("start_time", str(start_time)),
            ("limit", "30"),
            ("group_by", "project_id"),
            ("group_by", "line_item"),
        ]
        if page:
            params.append(("page", page))
        url = f"{base_url.rstrip('/')}/v1/organization/costs?{urllib.parse.urlencode(params)}"
        headers = {
            "Authorization": f"Bearer {admin_key}",
            "Accept": "application/json",
            "User-Agent": "cloudslash-plugin-openai-usage/0.1.0",
        }
        if org_id:
            headers["OpenAI-Organization"] = org_id

        req = urllib.request.Request(url, headers=headers, method="GET")
        try:
            with urllib.request.urlopen(req, timeout=30) as resp:
                payload = json.loads(resp.read().decode("utf-8"))
        except urllib.error.HTTPError as exc:
            body = exc.read().decode("utf-8", errors="replace")[:300]
            raise RuntimeError(f"OpenAI costs API returned HTTP {exc.code}: {body}") from exc
        except urllib.error.URLError as exc:
            raise RuntimeError(f"OpenAI costs API request failed: {exc.reason}") from exc

        for bucket in payload.get("data", []):
            buckets.append(bucket)
            if not detected_org:
                for item in bucket.get("results", []):
                    if item.get("organization_id"):
                        detected_org = str(item["organization_id"])
                        break

        if not payload.get("has_more"):
            break
        next_page = payload.get("next_page")
        if not next_page or next_page in seen_pages:
            raise RuntimeError("OpenAI costs API pagination cycle or missing next_page")
        seen_pages.add(str(next_page))
        page = str(next_page)

    return {"organization_id": detected_org or "openai-org", "lookback_days": lookback_days, "data": buckets}


def aggregate_costs(payload: dict[str, Any], default_lookback_days: int) -> dict[str, Any]:
    org_id = str(payload.get("organization_id") or os.environ.get("CLOUDSLASH_OPENAI_ORG_ID") or "openai-org")
    lookback_days = int(payload.get("lookback_days") or default_lookback_days)
    if lookback_days <= 0:
        lookback_days = 30

    grouped: dict[tuple[str, str], dict[str, Any]] = {}
    for bucket in payload.get("data", []):
        for result in bucket.get("results", []):
            project_id = str(result.get("project_id") or "default")
            line_item = str(result.get("line_item") or "unspecified")
            amount_obj = result.get("amount") or {}
            raw_val = amount_obj.get("value")
            currency = str(amount_obj.get("currency") or "usd").lower()

            cost_val: float | None = None
            if raw_val is not None:
                try:
                    cost_val = float(raw_val)
                except (TypeError, ValueError):
                    cost_val = None

            key = (project_id, line_item)
            entry = grouped.setdefault(
                key,
                {
                    "project_id": project_id,
                    "line_item": line_item,
                    "currency": currency,
                    "period_cost": 0.0,
                    "has_cost": False,
                    "bucket_count": 0,
                },
            )
            entry["bucket_count"] += 1
            if cost_val is not None and cost_val >= 0:
                entry["period_cost"] += cost_val
                entry["has_cost"] = True

    resources: list[dict[str, Any]] = []
    for (project_id, line_item), entry in sorted(grouped.items()):
        monthly_cost = 0.0
        if entry["has_cost"] and entry["currency"] == "usd":
            monthly_cost = round(entry["period_cost"] * (30.0 / lookback_days), 4)
        safe_item = "".join(ch if ch.isalnum() or ch in "-_." else "_" for ch in line_item.lower())
        resource_id = f"{project_id}/{safe_item}"
        resources.append(
            {
                "id": resource_id,
                "type": "model-usage",
                "service": "openai-api",
                "region": "global",
                "cost_monthly": monthly_cost,
                "tags": {
                    "project_id": project_id,
                    "line_item": line_item,
                },
                "properties": {
                    "project_id": project_id,
                    "line_item": line_item,
                    "currency": entry["currency"],
                    "period_cost": round(entry["period_cost"], 4) if entry["has_cost"] else None,
                    "lookback_days": lookback_days,
                    "bucket_count": entry["bucket_count"],
                },
            }
        )

    return {"provider": "openai", "account": org_id, "resources": resources}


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
            admin_key = os.environ.get("CLOUDSLASH_OPENAI_ADMIN_KEY", "").strip()
            if not admin_key:
                print(
                    "error: set CLOUDSLASH_OPENAI_ADMIN_KEY (or CLOUDSLASH_FIXTURE_PATH for offline mode)",
                    file=sys.stderr,
                )
                return 1
            base_url = os.environ.get("CLOUDSLASH_OPENAI_BASE_URL", "https://api.openai.com")
            org_id = os.environ.get("CLOUDSLASH_OPENAI_ORG_ID", "").strip()
            payload = fetch_live_costs(base_url, admin_key, org_id, lookback_days)
    except Exception as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1

    print(json.dumps(aggregate_costs(payload, lookback_days), indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

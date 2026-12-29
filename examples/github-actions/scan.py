#!/usr/bin/env python3
"""GitHub Actions billing minutes and stale self-hosted runner scanner (stdlib only).

Reads GET /orgs/{org}/settings/billing/actions and GET /orgs/{org}/actions/runners,
or reads a local JSON fixture when CLOUDSLASH_FIXTURE_PATH is set.
"""

import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request
from typing import Any


def github_get(url: str, token: str) -> Any:
    headers = {
        "Authorization": f"Bearer {token}",
        "Accept": "application/vnd.github+json",
        "X-GitHub-Api-Version": "2022-11-28",
        "User-Agent": "cloudslash-plugin-github-actions/0.1.0",
    }
    req = urllib.request.Request(url, headers=headers, method="GET")
    with urllib.request.urlopen(req, timeout=30) as resp:
        return json.loads(resp.read().decode("utf-8"))


def fetch_live(api_url: str, org: str, token: str) -> dict[str, Any]:
    base = api_url.rstrip("/")
    quoted_org = urllib.parse.quote(org, safe="")
    billing: dict[str, Any] | None = None
    runners: list[dict[str, Any]] = []
    errors: list[str] = []

    try:
        billing = github_get(f"{base}/orgs/{quoted_org}/settings/billing/actions", token)
    except urllib.error.HTTPError as exc:
        msg = f"billing endpoint HTTP {exc.code}"
        if exc.code in (403, 404, 410):
            print(f"warning: {msg} (continuing with runners only)", file=sys.stderr)
            errors.append(msg)
        else:
            raise RuntimeError(f"GitHub Actions {msg}") from exc
    except urllib.error.URLError as exc:
        raise RuntimeError(f"GitHub Actions billing request failed: {exc.reason}") from exc

    runners_failed = False
    for page in range(1, 51):
        try:
            payload = github_get(f"{base}/orgs/{quoted_org}/actions/runners?per_page=100&page={page}", token)
        except urllib.error.HTTPError as exc:
            msg = f"runners endpoint HTTP {exc.code}"
            if exc.code in (403, 404) and page == 1:
                print(f"warning: {msg}", file=sys.stderr)
                errors.append(msg)
                runners_failed = True
                break
            raise RuntimeError(f"GitHub Actions {msg}") from exc
        except urllib.error.URLError as exc:
            raise RuntimeError(f"GitHub Actions runners request failed: {exc.reason}") from exc

        batch = payload.get("runners", [])
        runners.extend(batch)
        if len(batch) < 100:
            break

    if billing is None and runners_failed:
        raise RuntimeError(f"GitHub Actions scan failed for org {org}: {', '.join(errors)}")

    return {"organization": org, "billing": billing, "runners": runners}


def build_output(payload: dict[str, Any]) -> dict[str, Any]:
    org = str(payload.get("organization") or os.environ.get("CLOUDSLASH_GITHUB_ORG") or "example-org")
    resources: list[dict[str, Any]] = []

    billing = payload.get("billing")
    if isinstance(billing, dict):
        total_minutes = billing.get("total_minutes_used", 0)
        included_minutes = billing.get("included_minutes", 0)
        paid_minutes = billing.get("total_paid_minutes_used", 0)
        breakdown = billing.get("minutes_used_breakdown") or {}

        # GitHub's billing/actions endpoint reports minutes, not contracted dollar rates.
        # Only report a non-zero cost when explicit cost data is present in the payload.
        explicit_cost = billing.get("total_paid_cost_usd")
        cost_monthly = 0.0
        if explicit_cost is not None:
            try:
                val = float(explicit_cost)
                if val >= 0:
                    cost_monthly = round(val, 4)
            except (TypeError, ValueError):
                cost_monthly = 0.0

        resources.append(
            {
                "id": f"{org}/actions-billing-summary",
                "type": "actions-billing",
                "service": "github-actions",
                "region": "global",
                "cost_monthly": cost_monthly,
                "tags": {"org": org},
                "properties": {
                    "total_minutes_used": total_minutes,
                    "included_minutes": included_minutes,
                    "total_paid_minutes_used": paid_minutes,
                    "minutes_used_breakdown": breakdown,
                    "cost_note": (
                        "explicit cost provided"
                        if explicit_cost is not None
                        else "minutes reported without unit pricing; set cost externally based on GitHub plan"
                    ),
                },
            }
        )

    for runner in payload.get("runners") or []:
        if not isinstance(runner, dict):
            continue
        status = str(runner.get("status") or "unknown").lower()
        busy = bool(runner.get("busy", False))
        # Flag offline self-hosted runners (stale/decommissioned registrations or idle capacity).
        if status == "online" and busy:
            continue
        runner_id = str(runner.get("id") or runner.get("name") or "")
        if not runner_id:
            continue
        name = str(runner.get("name") or runner_id)
        os_name = str(runner.get("os") or "unknown")
        labels = [str(lbl.get("name")) for lbl in runner.get("labels", []) if isinstance(lbl, dict) and lbl.get("name")]
        is_stale = status != "online"
        entry: dict[str, Any] = {
            "id": f"runner-{runner_id}",
            "type": "self-hosted-runner",
            "service": "github-actions",
            "region": "global",
            "cost_monthly": 0.0,
            "tags": {
                "org": org,
                "status": status,
                "os": os_name,
            },
            "properties": {
                "name": name,
                "os": os_name,
                "status": status,
                "busy": busy,
                "labels": labels,
                "stale": is_stale,
                "cost_note": "self-hosted runner compute cost is billed by host provider, not GitHub",
            },
        }
        if is_stale:
            entry["is_waste"] = True
            entry["waste_reason"] = f"Self-hosted runner is {status}"
            entry["risk_score"] = 45
            entry["suggested_action"] = "Remove stale runner registration or inspect host health"
            entry["projected_savings_usd"] = 0.0
        resources.append(entry)

    return {"provider": "github", "account": org, "resources": resources}


def main() -> int:
    fixture_path = os.environ.get("CLOUDSLASH_FIXTURE_PATH", "").strip()
    try:
        if fixture_path:
            with open(fixture_path, "r", encoding="utf-8") as fh:
                payload = json.load(fh)
        else:
            token = os.environ.get("CLOUDSLASH_GITHUB_TOKEN", "").strip()
            org = os.environ.get("CLOUDSLASH_GITHUB_ORG", "").strip()
            if not token or not org:
                print(
                    "error: set CLOUDSLASH_GITHUB_TOKEN and CLOUDSLASH_GITHUB_ORG "
                    "(or CLOUDSLASH_FIXTURE_PATH for offline mode)",
                    file=sys.stderr,
                )
                return 1
            api_url = os.environ.get("CLOUDSLASH_GITHUB_API_URL", "https://api.github.com")
            payload = fetch_live(api_url, org, token)
    except Exception as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1

    print(json.dumps(build_output(payload), indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

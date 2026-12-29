#!/usr/bin/env python3
"""Generic SaaS seat and licensing CSV importer (stdlib only).

Reads a CSV export of SaaS licenses/seats (CLOUDSLASH_CSV_PATH or
CLOUDSLASH_FIXTURE_PATH) and flags seats that have been inactive for at least
CLOUDSLASH_INACTIVE_DAYS days, preserving exact monthly costs from the CSV.
"""

import csv
import datetime
import os
import json
import sys
from typing import Any


def parse_date(raw: str) -> datetime.date | None:
    value = raw.strip()
    if not value:
        return None
    # Support YYYY-MM-DD and full ISO timestamps.
    candidate = value.split("T", 1)[0].split(" ", 1)[0]
    try:
        return datetime.date.fromisoformat(candidate)
    except ValueError:
        return None


def parse_cost(raw: str) -> tuple[float, bool]:
    value = raw.strip().lstrip("$").replace(",", "")
    if not value:
        return 0.0, False
    try:
        amount = float(value)
    except ValueError:
        return 0.0, False
    if amount < 0:
        return 0.0, False
    return round(amount, 4), True


def first_value(row: dict[str, str], keys: tuple[str, ...]) -> str:
    for key in keys:
        if key in row and row[key] is not None and row[key].strip() != "":
            return row[key].strip()
    return ""


def scan_csv(csv_path: str, inactive_days: int, as_of: datetime.date, account: str) -> dict[str, Any]:
    resources: list[dict[str, Any]] = []

    with open(csv_path, "r", encoding="utf-8", newline="") as fh:
        # Skip comment lines starting with '#' so fixtures can include clear labels.
        filtered = (line for line in fh if not line.lstrip().startswith("#"))
        reader = csv.DictReader(filtered)
        if not reader.fieldnames:
            raise RuntimeError("CSV file is missing a header row")

        for idx, raw_row in enumerate(reader, start=1):
            row = {(k or "").strip().lower(): (v or "").strip() for k, v in raw_row.items()}
            vendor = first_value(row, ("vendor", "app", "saas", "service", "product")) or "unknown-saas"
            user = first_value(row, ("user", "email", "member", "assignee"))
            if not user:
                continue
            status = first_value(row, ("status", "state")).lower() or "active"
            if status in ("deactivated", "removed", "archived", "disabled", "revoked"):
                continue

            seat_type = first_value(row, ("seat_type", "plan", "tier", "license", "role")) or "standard"
            department = first_value(row, ("department", "team", "cost_center"))
            last_active_raw = first_value(row, ("last_active_at", "last_active", "last_login", "last_seen"))
            last_active_date = parse_date(last_active_raw)

            days_inactive: int | None = None
            is_inactive = False
            if last_active_date is None:
                # Never-used active seat.
                is_inactive = True
            else:
                days_inactive = (as_of - last_active_date).days
                is_inactive = days_inactive >= inactive_days

            if not is_inactive:
                continue

            cost_raw = first_value(row, ("monthly_cost", "cost_monthly", "cost_usd", "price_monthly"))
            monthly_cost, cost_known = parse_cost(cost_raw)

            safe_vendor = "".join(ch if ch.isalnum() or ch in "-_." else "-" for ch in vendor.lower())
            safe_user = "".join(ch if ch.isalnum() or ch in "-_.@" else "-" for ch in user.lower())
            tags = {"vendor": vendor, "seat_type": seat_type}
            if department:
                tags["department"] = department

            if days_inactive is None:
                waste_reason = "Active seat has no recorded activity date"
            else:
                waste_reason = f"Active seat inactive for {days_inactive} days (threshold: {inactive_days})"

            resources.append(
                {
                    "id": f"{safe_vendor}/{safe_user}",
                    "type": "saas-seat",
                    "service": safe_vendor,
                    "region": "global",
                    "cost_monthly": monthly_cost,
                    "is_waste": True,
                    "waste_reason": waste_reason,
                    "risk_score": 70,
                    "suggested_action": "Reclaim or downgrade inactive license",
                    "projected_savings_usd": monthly_cost,
                    "tags": tags,
                    "properties": {
                        "vendor": vendor,
                        "user": user,
                        "seat_type": seat_type,
                        "status": status,
                        "department": department or None,
                        "last_active_at": last_active_date.isoformat() if last_active_date else None,
                        "days_inactive": days_inactive,
                        "inactive_threshold_days": inactive_days,
                        "cost_in_csv": cost_known,
                        "row_number": idx,
                    },
                }
            )

    return {"provider": "saas", "account": account, "resources": resources}


def main() -> int:
    csv_path = (
        os.environ.get("CLOUDSLASH_CSV_PATH", "").strip()
        or os.environ.get("CLOUDSLASH_FIXTURE_PATH", "").strip()
    )
    if not csv_path:
        print("error: set CLOUDSLASH_CSV_PATH to a SaaS seat export CSV file", file=sys.stderr)
        return 1

    try:
        inactive_days = int(os.environ.get("CLOUDSLASH_INACTIVE_DAYS", "30"))
        if inactive_days < 0:
            raise ValueError("must be >= 0")
    except ValueError as exc:
        print(f"error: invalid CLOUDSLASH_INACTIVE_DAYS: {exc}", file=sys.stderr)
        return 1

    as_of_raw = os.environ.get("CLOUDSLASH_AS_OF", "").strip()
    if as_of_raw:
        as_of = parse_date(as_of_raw)
        if as_of is None:
            print("error: CLOUDSLASH_AS_OF must be an ISO date (YYYY-MM-DD)", file=sys.stderr)
            return 1
    else:
        as_of = datetime.date.today()

    account = os.environ.get("CLOUDSLASH_ACCOUNT", "").strip() or "csv-import"

    try:
        output = scan_csv(csv_path, inactive_days, as_of, account)
    except Exception as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1

    print(json.dumps(output, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

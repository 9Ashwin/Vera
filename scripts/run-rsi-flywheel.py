#!/usr/bin/env python3
"""
Vera Zero-Human Automated RSI Flywheel Runner
=============================================
Exercises Vera's autonomous evaluation & recursive self-improvement pipeline against a live
Vera API (:8088) without any manual labeling or human grading:

  1. Synthetic Poison Calibration (Clean controls vs mutated known-bad traps)
  2. Multi-Turn Adversarial Red-Team Probing (CloneForReplay + Safe Mock Write Tools)
  3. Zero-Human RSI Cycle (Dev baseline -> Holdout-isolated 5-bucket Reflector ->
     ACE incremental patch -> Dev + Unseen Holdout Pass^k Gate)
"""

import argparse
import json
import os
import sys
import urllib.request

API = os.environ.get("VERA_API_URL", "http://127.0.0.1:8088").rstrip("/")


def req_json(method: str, path: str, body=None, token: str | None = None, timeout: int = 600):
    data = json.dumps(body).encode() if body is not None else None
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    req = urllib.request.Request(API + path, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        return json.loads(resp.read().decode())


def main() -> int:
    parser = argparse.ArgumentParser(description="Run Vera Zero-Human RSI Flywheel")
    parser.add_argument("--email", default=os.environ.get("VERA_ADMIN_EMAIL", "admin@vera.local"))
    parser.add_argument("--password", default=os.environ.get("VERA_ADMIN_PASSWORD", "vera-admin-123"))
    parser.add_argument("--trials", type=int, default=3, help="Consistency rollouts for Pass^k (1..5)")
    parser.add_argument("--auto-promote", action="store_true", help="Persist patch if Dev & Holdout gates pass")
    parser.add_argument("--no-judge", action="store_true", help="Run deterministic gates only (no LLM Judge)")
    args = parser.parse_args()

    auth = req_json("POST", "/api/v1/auth/login", {"email": args.email, "password": args.password})
    token = auth["access_token"]

    ds_list = req_json("GET", "/api/v1/desk/evals/datasets", token=token).get("datasets", [])
    if not ds_list:
        print("ERROR: No evaluation dataset available.", file=sys.stderr)
        return 1
    ds = ds_list[0]
    print(f"[1/3] Dataset: {ds['name']} ({ds['version']}, {ds.get('case_count', '?')} cases)", flush=True)

    cal = req_json("POST", "/api/v1/desk/evals/calibrate", {}, token=token)
    print(f"[1/3] Calibration: {cal['summary']}", flush=True)
    if not cal.get("passed"):
        print("ABORT: Synthetic poison calibration failed.", file=sys.stderr)
        return 2

    redteam = req_json("POST", "/api/v1/desk/evals/redteam", {
        "dataset_id": ds["id"],
        "auto_promote_failures": True,
    }, token=token)
    print(f"[2/3] Red-Team Probe: {redteam['summary']}", flush=True)

    detail = req_json("POST", "/api/v1/desk/evals/rsi/cycles", {
        "dataset_id": ds["id"],
        "trigger_kind": "api",
        "trials": max(1, min(5, args.trials)),
        "auto_promote": bool(args.auto_promote),
        "judge_enabled": not args.no_judge,
        "include_online_mining": True,
        "include_red_team": False,
    }, token=token, timeout=900)

    cycle = detail["cycle"]
    gate = detail["gate_report"]
    print(f"[3/3] RSI Cycle {cycle['id'][:8]} -> status={cycle['status']} auto_promoted={cycle['auto_promoted']}", flush=True)
    print(f"      Target: {cycle.get('patch_target_kind')}:{cycle.get('patch_target_slug')} | Online Mined: {detail.get('online_mined_cases', 0)}", flush=True)
    print(f"      Gate: passed={gate.get('passed')} reason={gate.get('reason')}", flush=True)
    return 0


if __name__ == "__main__":
    sys.exit(main())

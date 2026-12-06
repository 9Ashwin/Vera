#!/usr/bin/env python3
"""Reproducible Real-LLM Eval Studio Benchmark & Memory Ablation Runner for Vera v2.1+.

Executes strictly against a running Vera API instance backed by real LLM credentials:
  1. Records active non-secret model runtime configuration (/api/v1/desk/models/catalog, /settings)
  2. default (ZH) workspace:
     - 34-case `电商全链路回归评测集` A/B comparison: memory_mode="off" vs "on"
     - 3-scenario VitaBench-2.0 counterfactual Memory Ablation (/api/v1/desk/evals/memory-ablation)
     - 16-case `Meituan SOP-Maze 客服流程与风控质检集 (16)` (memory_mode="on")
  3. global-flagship (EN) workspace:
     - 20-case `Global E-Commerce After-Sales Suite` (memory_mode="on")
     - 15-case `Sierra tau-bench Retail Policy & Tool-State Suite (15)` (memory_mode="on")

Outputs structured JSON with per-suite KPIs, A/B deltas, counterfactual verdicts,
and failure breakdowns. Zero API keys or secrets are ever read or emitted.
"""

from __future__ import annotations

import argparse
import datetime as dt
import json
import os
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path
from typing import Any


def log(msg: str) -> None:
    print(msg, flush=True)


def req_json(
    api_url: str,
    method: str,
    path: str,
    body: dict[str, Any] | None = None,
    token: str | None = None,
    timeout: int = 900,
) -> Any:
    url = api_url.rstrip("/") + path
    data = json.dumps(body).encode("utf-8") if body is not None else None
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            return json.loads(resp.read().decode("utf-8"))
    except urllib.error.HTTPError as exc:
        err_body = exc.read().decode("utf-8", errors="replace")[:500]
        raise RuntimeError(f"{method} {path} HTTP {exc.code}: {err_body}") from exc


def find_dataset(datasets: list[dict[str, Any]], expected_name: str) -> dict[str, Any]:
    for ds in datasets:
        if ds.get("name") == expected_name:
            return ds
    names = [str(ds.get("name", "")) for ds in datasets]
    raise RuntimeError(f"Dataset {expected_name!r} not found. Available: {names}")


def summarize_case(row: dict[str, Any]) -> dict[str, Any]:
    reply = str(row.get("actual_response") or "")
    return {
        "case_key": row.get("case_key"),
        "category": row.get("category"),
        "split": row.get("split"),
        "score": row.get("score"),
        "passed": row.get("passed"),
        "critical_failure": row.get("critical_failure"),
        "failure_reasons": row.get("failure_reasons") or [],
        "judge_reason": row.get("judge_reason") or "",
        "tools_called": row.get("tools_called") or [],
        "tool_sequence": row.get("tool_sequence") or [],
        "latency_ms": row.get("latency_ms"),
        "total_tokens": row.get("total_tokens"),
        "actual_response_snippet": reply[:400],
    }


def run_suite(
    api_url: str,
    token: str,
    dataset: dict[str, Any],
    candidate_name: str,
    memory_mode: str,
    timeout: int,
) -> dict[str, Any]:
    ds_id = dataset["id"]
    ds_name = dataset["name"]
    log(f"-> Running [{ds_name}] candidate={candidate_name} memory_mode={memory_mode} ...")
    t0 = time.monotonic()
    detail = req_json(
        api_url,
        "POST",
        "/api/v1/desk/evals/runs",
        {
            "dataset_id": ds_id,
            "candidate_name": candidate_name,
            "memory_mode": memory_mode,
            "judge_enabled": True,
            "trials": 1,
        },
        token=token,
        timeout=timeout,
    )
    elapsed_s = round(time.monotonic() - t0, 2)
    run = detail.get("run", {})
    raw_results = detail.get("results") or []
    passed = int(run.get("passed_cases") or 0)
    total = int(run.get("total_cases") or len(raw_results) or 0)
    pass_rate = round((passed / total) * 100.0, 2) if total else 0.0
    log(
        f"   Done in {elapsed_s}s: passed={passed}/{total} ({pass_rate:.1f}%) "
        f"avg_score={float(run.get('avg_score') or 0):.2f} "
        f"crit={int(run.get('critical_failures') or 0)} "
        f"decision={run.get('decision')} "
        f"avg_latency={run.get('avg_latency_ms')}ms "
        f"tokens={run.get('total_tokens')}"
    )
    cases = [summarize_case(r) for r in raw_results]
    failures = [c for c in cases if not c["passed"] or c["critical_failure"]]
    return {
        "dataset_id": ds_id,
        "dataset_name": ds_name,
        "memory_mode": memory_mode,
        "elapsed_seconds": elapsed_s,
        "pass_rate_pct": pass_rate,
        "run": run,
        "failures": failures,
        "cases": cases,
    }


def extract_safe_model_info(api_url: str, token: str) -> dict[str, Any]:
    catalog = req_json(api_url, "GET", "/api/v1/desk/models/catalog", token=token)
    settings_res = req_json(api_url, "GET", "/api/v1/desk/settings", token=token)
    settings_dto = settings_res.get("settings") or {}
    return {
        "active_provider": catalog.get("active_provider"),
        "slots": catalog.get("slots") or [],
        "router_status": catalog.get("router_status"),
        "primary_model": settings_dto.get("primary_model"),
        "embedding_model": settings_dto.get("embedding_model"),
    }


def main() -> int:
    parser = argparse.ArgumentParser(description="Run Vera real-LLM Eval Studio benchmark & memory ablation")
    parser.add_argument("--api-url", default=os.environ.get("VERA_API_URL", "http://127.0.0.1:8088"), help="Vera API base URL")
    parser.add_argument("--out", default=".local/benchmark-v2.1.json", help="Output JSON report path")
    parser.add_argument("--timeout", type=int, default=900, help="Per-suite HTTP timeout in seconds")
    args = parser.parse_args()

    api_url = args.api_url.rstrip("/")
    healthz = req_json(api_url, "GET", "/healthz")
    log(f"Target healthz: version={healthz.get('version')} commit={healthz.get('commit')} status={healthz.get('status')}")

    auth_zh = req_json(
        api_url,
        "POST",
        "/api/v1/auth/login",
        {
            "email": os.environ.get("VERA_ADMIN_EMAIL", "admin@vera.local"),
            "password": os.environ.get("VERA_ADMIN_PASSWORD", "vera-admin-123"),
        },
    )
    zh_tok = auth_zh["access_token"]

    workspaces = req_json(api_url, "GET", "/api/v1/desk/workspaces", token=zh_tok).get("workspaces", [])
    en_ws = next((w for w in workspaces if w.get("slug") == "global-flagship"), None)
    if not en_ws:
        raise RuntimeError("Workspace 'global-flagship' not found")
    en_tok = req_json(api_url, "POST", f"/api/v1/desk/workspaces/{en_ws['id']}/switch", token=zh_tok)["access_token"]

    model_info = extract_safe_model_info(api_url, zh_tok)
    log(
        f"Active LLM config: provider={model_info.get('active_provider')} "
        f"primary={model_info.get('primary_model')} embedding={model_info.get('embedding_model')}"
    )

    zh_ds_res = req_json(api_url, "GET", "/api/v1/desk/evals/datasets", token=zh_tok)
    zh_datasets = zh_ds_res.get("datasets", [])
    en_ds_res = req_json(api_url, "GET", "/api/v1/desk/evals/datasets", token=en_tok)
    en_datasets = en_ds_res.get("datasets", [])

    ds_zh_aftersales = find_dataset(zh_datasets, "电商全链路回归评测集")
    ds_zh_sop = find_dataset(zh_datasets, "Meituan SOP-Maze 客服流程与风控质检集 (16)")
    ds_en_aftersales = find_dataset(en_datasets, "Global E-Commerce After-Sales Suite")
    ds_en_taubench = find_dataset(en_datasets, "Sierra tau-bench Retail Policy & Tool-State Suite (15)")

    # 1. ZH 34-case A/B memory ablation: off vs on
    run_zh_off = run_suite(api_url, zh_tok, ds_zh_aftersales, "v2.1-memory-off", "off", args.timeout)
    run_zh_on = run_suite(api_url, zh_tok, ds_zh_aftersales, "v2.1-memory-on", "on", args.timeout)

    run_a_id = run_zh_off["run"]["id"]
    run_b_id = run_zh_on["run"]["id"]
    log(f"-> Comparing memory_mode off ({run_a_id}) vs on ({run_b_id}) ...")
    ab_compare = req_json(
        api_url,
        "GET",
        f"/api/v1/desk/evals/compare?run_a={run_a_id}&run_b={run_b_id}",
        token=zh_tok,
        timeout=args.timeout,
    )
    log(
        f"   Compare delta: avg_score={ab_compare.get('avg_score_delta'):+.2f} "
        f"pass_rate={ab_compare.get('pass_rate_delta'):+.2f} "
        f"improved={ab_compare.get('improved_count')} "
        f"regressed={ab_compare.get('regressed_count')} "
        f"unchanged={ab_compare.get('unchanged_count')}"
    )

    # 2. VitaBench-2.0 3-scenario counterfactual memory ablation
    log("-> Running 3-scenario counterfactual memory ablation ...")
    ablation = req_json(
        api_url,
        "POST",
        "/api/v1/desk/evals/memory-ablation",
        {},
        token=zh_tok,
        timeout=args.timeout,
    )
    log(
        f"   Ablation: null={float(ablation.get('null_pass_rate') or 0) * 100:.1f}% "
        f"memory={float(ablation.get('memory_pass_rate') or 0) * 100:.1f}% "
        f"delta={float(ablation.get('pass_rate_delta') or 0) * 100:+.1f}% "
        f"override_safe={ablation.get('override_safe')} "
        f"reuse_gain={ablation.get('reuse_gain')} "
        f"isolation_safe={ablation.get('isolation_safe')}"
    )

    # 3. Remaining flagship ZH & EN suites (memory_mode="on")
    run_zh_sop = run_suite(api_url, zh_tok, ds_zh_sop, "v2.1-sop-maze", "on", args.timeout)
    run_en_aftersales = run_suite(api_url, en_tok, ds_en_aftersales, "v2.1-en-aftersales", "on", args.timeout)
    run_en_taubench = run_suite(api_url, en_tok, ds_en_taubench, "v2.1-taubench-retail", "on", args.timeout)

    report = {
        "generated_at_utc": dt.datetime.now(dt.timezone.utc).isoformat(),
        "api_url": api_url,
        "healthz": healthz,
        "otlp_target": zh_ds_res.get("otlp_target"),
        "model_runtime": model_info,
        "suites": {
            "ecommerce_aftersales_zh_memory_off": run_zh_off,
            "ecommerce_aftersales_zh_memory_on": run_zh_on,
            "opensource_meituan_sop_maze_zh": run_zh_sop,
            "ecommerce_aftersales_en": run_en_aftersales,
            "opensource_taubench_retail_en": run_en_taubench,
        },
        "memory_ab_compare": {
            "avg_score_delta": ab_compare.get("avg_score_delta"),
            "pass_rate_delta": ab_compare.get("pass_rate_delta"),
            "improved_count": ab_compare.get("improved_count"),
            "regressed_count": ab_compare.get("regressed_count"),
            "unchanged_count": ab_compare.get("unchanged_count"),
            "ab_stats": ab_compare.get("ab_stats"),
            "wow_metrics_a": ab_compare.get("wow_metrics_a"),
            "wow_metrics_b": ab_compare.get("wow_metrics_b"),
            "changed_cases": [c for c in (ab_compare.get("cases") or []) if c.get("status") != "unchanged"],
        },
        "memory_counterfactual_ablation": ablation,
    }

    out_path = Path(args.out)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    os.chmod(out_path, 0o644)

    log("\n=== SUMMARY ===")
    for key, res in report["suites"].items():
        r = res["run"]
        log(
            f"  {key}: {r.get('passed_cases')}/{r.get('total_cases')} ({res['pass_rate_pct']:.1f}%) "
            f"| avg={float(r.get('avg_score') or 0):.2f} | crit={r.get('critical_failures')} "
            f"| decision={r.get('decision')} | avg_lat={r.get('avg_latency_ms')}ms | {res['elapsed_seconds']}s"
        )
    log(f"Saved full JSON report to {out_path}")
    return 0


if __name__ == "__main__":
    sys.exit(main())

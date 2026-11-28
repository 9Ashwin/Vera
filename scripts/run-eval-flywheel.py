#!/usr/bin/env python3
"""
Vera Production AI Quality Flywheel Simulator
=============================================
Exercises the complete end-to-end customer-support quality flywheel against a live
Vera API (:8088) + sample-commerce (:8090) + Langfuse OTLP/Cloud stack:

  1. Simulated multi-store inbound traffic (EN Global Store + ZH Flagship Store):
     - Order & carrier tracking lookup + policy RAG citation
     - High-value refund request routed into Operator Approval queue
     - Ticket creation & conversation resolution triggering Online Auto-QA
  2. Negative-feedback -> Knowledge Mining -> KB Adoption + Eval Badcase Promotion
  3. Dual-candidate Eval Studio A/B Benchmark (baseline vs candidate) synced to Langfuse Cloud
"""

import json
import os
import sys
import urllib.request

API = os.environ.get("VERA_API_URL", "http://127.0.0.1:8088")


def log(msg: str) -> None:
    print(msg, flush=True)


def req_json(method: str, path: str, body=None, token: str | None = None, timeout: int = 600):
    data = json.dumps(body).encode() if body is not None else None
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    req = urllib.request.Request(API + path, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        return json.loads(resp.read().decode())


def post_sse(path: str, body: dict, token: str, timeout: int = 120) -> str:
    req = urllib.request.Request(
        API + path,
        data=json.dumps(body).encode(),
        headers={"Content-Type": "application/json", "Authorization": f"Bearer {token}"},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        return resp.read().decode("utf-8", errors="replace")


def simulate_store_flywheel(
    label: str,
    workspace_slug: str,
    desk_token: str,
    buyer_ext: str,
    buyer_name: str,
    showcase_prompt: str,
    resolved_prompt: str,
    edge_question: str,
    adopted_kb_title: str,
    adopted_kb_content: str,
    ticket_title: str,
    ticket_desc: str,
    strict_prompt_override: str,
) -> None:
    log(f"\n================ [{label}] Stage 1: Inbound Traffic & Auto-QA ================")
    vis = req_json("POST", "/api/v1/visitor/token", {
        "workspace_slug": workspace_slug,
        "external_id": buyer_ext,
        "display_name": buyer_name,
    })
    v_tok = vis["token"]

    # 1a. Active showcase conversation (order lookup + policy RAG)
    c1 = req_json("POST", "/api/v1/visitor/conversations", {"channel_kind": "web"}, token=v_tok)
    log(f"[{label}] Sending showcase order+policy turn ({buyer_ext})...")
    _ = post_sse(f"/api/v1/visitor/conversations/{c1['id']}/messages", {"content": showcase_prompt}, v_tok)

    # Create a realistic linked ticket for this conversation
    req_json("POST", "/api/v1/desk/tickets", {
        "conversation_id": c1["id"],
        "title": ticket_title,
        "description": ticket_desc,
        "category": "shipping",
        "priority": "normal",
    }, token=desk_token)

    # 1b. Second conversation resolved by operator -> triggers automated 4-dimension Auto-QA
    c2 = req_json("POST", "/api/v1/visitor/conversations", {"channel_kind": "web"}, token=v_tok)
    log(f"[{label}] Sending conversation for Auto-QA inspection...")
    _ = post_sse(f"/api/v1/visitor/conversations/{c2['id']}/messages", {"content": resolved_prompt}, v_tok)
    try:
        req_json("POST", f"/api/v1/desk/conversations/{c2['id']}/resolve", {}, token=desk_token)
        log(f"[{label}] Resolved conversation #{c2['id'][:8]} -> Auto-QA triggered.")
    except Exception as exc:
        log(f"[{label}] Note: resolve/QA hook returned {exc}")

    # Stage 2: Edge-case negative feedback -> Knowledge Mining -> KB Adoption + Eval Promotion
    log(f"================ [{label}] Stage 2: Badcase -> KB Mining & Eval Flywheel ================")
    c3 = req_json("POST", "/api/v1/visitor/conversations", {"channel_kind": "web"}, token=v_tok)
    _ = post_sse(f"/api/v1/visitor/conversations/{c3['id']}/messages", {"content": edge_question}, v_tok)
    msgs = req_json("GET", f"/api/v1/visitor/conversations/{c3['id']}/messages", token=v_tok).get("messages", [])
    assistant_msgs = [m for m in msgs if m.get("role") == "assistant"]
    if assistant_msgs:
        last_msg_id = assistant_msgs[-1]["id"]
        fb = req_json(
            "POST",
            f"/api/v1/visitor/conversations/{c3['id']}/messages/{last_msg_id}/feedback",
            {"rating": "down", "reason": "Missing explicit weekend courier pickup policy"},
            token=v_tok,
        )
        fb_id = fb.get("id")
        if fb_id:
            try:
                req_json("POST", f"/api/v1/desk/feedback/{fb_id}/promote-eval", {}, token=desk_token)
                log(f"[{label}] Promoted thumbs-down feedback {fb_id[:8]} into Eval Studio regression suite.")
            except Exception as exc:
                log(f"[{label}] Promote feedback skipped: {exc}")

    # Adopt pending knowledge mining item into live KB (if queued)
    mining_items = req_json("GET", "/api/v1/desk/knowledge/mining?status=pending", token=desk_token).get("items", [])
    if mining_items:
        item = mining_items[0]
        req_json("POST", f"/api/v1/desk/knowledge/mining/{item['id']}/adopt", {
            "title": adopted_kb_title,
            "category": "Shipping & Claims" if workspace_slug == "global-flagship" else "物流与运费",
            "content": adopted_kb_content,
        }, token=desk_token)
        log(f"[{label}] Adopted Knowledge Mining item into live KB: {adopted_kb_title}")

    # Stage 3: Dual-Candidate Eval Studio A/B Benchmark + Langfuse Cloud Sync
    log(f"================ [{label}] Stage 3: Eval Studio A/B Runs + Langfuse Sync ================")
    ds_res = req_json("GET", "/api/v1/desk/evals/datasets", token=desk_token)
    otlp = ds_res.get("otlp_target", "local_only")
    ds = ds_res["datasets"][0]
    ds_id = ds["id"]
    log(f"[{label}] Dataset: {ds['name']} ({ds['version']}, {ds.get('case_count', '?')} cases) | Telemetry: {otlp}")

    run_a = req_json("POST", "/api/v1/desk/evals/runs", {
        "dataset_id": ds_id,
        "candidate_name": "baseline-v0.1",
        "judge_enabled": True,
    }, token=desk_token, timeout=600)
    ra = run_a["run"]
    log(
        f"[{label}] Run A ({ra['candidate_name']}): "
        f"decision={ra['decision']} avg={ra['avg_score']:.1f} "
        f"passed={ra['passed_cases']}/{ra['total_cases']} critical_fail={ra['critical_failures']}"
    )

    run_b = req_json("POST", "/api/v1/desk/evals/runs", {
        "dataset_id": ds_id,
        "candidate_name": "vera-v0.1.0-grounded",
        "prompt_override": strict_prompt_override,
        "judge_enabled": True,
    }, token=desk_token, timeout=600)
    rb = run_b["run"]
    log(
        f"[{label}] Run B ({rb['candidate_name']}): "
        f"decision={rb['decision']} avg={rb['avg_score']:.1f} "
        f"passed={rb['passed_cases']}/{rb['total_cases']} critical_fail={rb['critical_failures']}"
    )

    diff = req_json(
        "GET",
        f"/api/v1/desk/evals/compare?run_a={ra['id']}&run_b={rb['id']}",
        token=desk_token,
    )
    log(
        f"[{label}] A/B Diff: avg_delta={diff['avg_score_delta']:+.1f} "
        f"(improved={diff['improved_count']}, regressed={diff['regressed_count']}, unchanged={diff['unchanged_count']})"
    )


def main() -> int:
    zh_auth = req_json("POST", "/api/v1/auth/login", {"email": "admin@vera.local", "password": "vera-admin-123"})
    zh_tok = zh_auth["access_token"]

    ws_list = req_json("GET", "/api/v1/desk/workspaces", token=zh_tok)["workspaces"]
    en_ws = next(w for w in ws_list if w["slug"] == "global-flagship")
    en_tok = req_json("POST", f"/api/v1/desk/workspaces/{en_ws['id']}/switch", token=zh_tok)["access_token"]

    # Run EN Global Store Flywheel
    simulate_store_flywheel(
        label="EN Global Store",
        workspace_slug="global-flagship",
        desk_token=en_tok,
        buyer_ext="buyer-global-alice",
        buyer_name="Alice Carter (VIP)",
        showcase_prompt="Hi, could you check order GLB-10086 shipping status and explain your 7-day return shipping policy?",
        resolved_prompt="How long does an approved refund take to return to my original payment method?",
        edge_question="Do you offer weekend express courier doorstep pickup for warranty exchanges?",
        adopted_kb_title="Weekend Express Pickup & Warranty Exchange Guide",
        adopted_kb_content="# Weekend Express Pickup\n\nVerified warranty exchanges qualify for complimentary doorstep courier pickup Monday through Sunday (09:00–19:00 local time) in metro areas.",
        ticket_title="GLB-10086 Delivery Confirmation & Return Shipping Inquiry",
        ticket_desc="VIP member checked GLB-10086 delivery details and return shipping protection coverage.",
        strict_prompt_override=(
            "Lead with a concise, policy-grounded answer in English. Always echo the verified order_id, "
            "item name, amount, carrier tracking number, and status returned by tools. Clearly cite official "
            "policy rules and never skip two-tier approval boundaries."
        ),
    )

    # Run ZH Flagship Store Flywheel
    simulate_store_flywheel(
        label="ZH Flagship Store",
        workspace_slug="default",
        desk_token=zh_tok,
        buyer_ext="buyer-alice",
        buyer_name="Alice Lin (VIP)",
        showcase_prompt="你好，帮我查一下订单 ORD-10086 的物流签收状态，另外七天无理由退货运费险怎么赔付？",
        resolved_prompt="电子普通发票在签收后几天内可以补开？",
        edge_question="请问周末支持顺丰免费上门取件办理质保换新吗？",
        adopted_kb_title="周末上门取件与质保换新服务说明",
        adopted_kb_content="# 周末上门取件与质保换新\n\n经核验属于官方质保换新范围内的订单，核心城市支持周一至周日 09:00–19:00 免费安排快递上门取件，无需客户垫付运费。",
        ticket_title="ORD-10086 签收状态核验与运费险咨询跟进",
        ticket_desc="VIP 买家咨询无线降噪耳机 Pro 签收详情与七天无理由运费险赔付口径。",
        strict_prompt_override=(
            "优先给出简洁准确的中文结论并引用官方政策要点；调用订单/物流查询工具后必须明确列出订单号、商品名称、金额、"
            "承运商单号与当前状态；超 500 元退款严格走人工审批，遇转人工诉求立即转接。"
        ),
    )

    log("\nALL_FLYWHEEL_STAGES_COMPLETE")
    return 0


if __name__ == "__main__":
    sys.exit(main())

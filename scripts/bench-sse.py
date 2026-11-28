#!/usr/bin/env python3
"""Async SSE Streaming Performance Benchmark for Vera Customer Support Agent.

Measures production Agent streaming KPIs:
  - TTFT (Time-To-First-Token): P50 / P95 / P99 (ms)
  - TPOT (Time-Per-Output-Token / chunk delta interval): avg / P95 (ms)
  - E2E Latency: P50 / P95 / P99 (ms)
  - Goodput: % of requests returning HTTP 200 + valid RUN_FINISHED + non-empty content within SLA
  - Disconnect Resilience: intentional mid-stream client abort verification

Zero external Python dependencies (pure stdlib asyncio).

Usage:
  python3 scripts/bench-sse.py --url http://127.0.0.1:8088 --concurrency 4 --requests 8 --sla-ms 15000
"""

from __future__ import annotations

import argparse
import asyncio
import json
import math
import statistics
import time
import urllib.parse
import urllib.request
from dataclasses import dataclass, field


SAMPLE_PROMPTS = [
    "七天无理由退换货怎么办理？退款多久到账？",
    "这东西塑封拆开了还能不要退回去吗？",
    "我刚买完你们就降价了，这差价怎么算啊？",
    "退货运费险怎么赔付？",
    "公司财务报销一定要开增值税专用发票，我要提供啥资料？",
    "我在云仓存了两件小东西，能不能合在一起寄省邮费？",
    "帮我查一下订单 ORD-10086 的商品、金额和签收状态",
    "预售商品付了定金后来不想要了，定金还能退回来吗？",
]


@dataclass
class SampleResult:
    index: int
    prompt: str
    http_status: int = 0
    ttft_ms: float = 0.0
    e2e_ms: float = 0.0
    server_ttft_ms: float = 0.0
    server_latency_ms: float = 0.0
    delta_count: int = 0
    char_count: int = 0
    tpot_ms: float = 0.0
    run_finished: bool = False
    error: str = ""
    delta_timestamps: list[float] = field(default_factory=list)


def percentile(values: list[float], p: float) -> float:
    if not values:
        return 0.0
    ordered = sorted(values)
    k = (len(ordered) - 1) * (p / 100.0)
    f = math.floor(k)
    c = math.ceil(k)
    if f == c:
        return ordered[int(k)]
    return ordered[f] * (c - k) + ordered[c] * (k - f)


def issue_visitor_token(base_url: str, external_id: str) -> str:
    req = urllib.request.Request(
        f"{base_url.rstrip('/')}/api/v1/visitor/token",
        data=json.dumps({"external_id": external_id, "display_name": "Perf Bench Visitor"}).encode(),
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=15) as resp:
        data = json.loads(resp.read().decode())
        return data.get("token") or data.get("access_token") or ""


def create_conversation(base_url: str, token: str) -> str:
    req = urllib.request.Request(
        f"{base_url.rstrip('/')}/api/v1/visitor/conversations",
        data=b"{}",
        headers={"Content-Type": "application/json", "Authorization": f"Bearer {token}"},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=15) as resp:
        data = json.loads(resp.read().decode())
        conv = data.get("conversation") or data
        return conv["id"]


async def read_http_stream(
    host: str,
    port: int,
    path: str,
    token: str,
    body_bytes: bytes,
    abort_after_first_token: bool = False,
    timeout_s: float = 60.0,
) -> tuple[int, list[tuple[float, dict]], str]:
    reader, writer = await asyncio.wait_for(asyncio.open_connection(host, port), timeout=10.0)
    events: list[tuple[float, dict]] = []
    status_code = 0
    err_msg = ""
    try:
        headers = (
            f"POST {path} HTTP/1.1\r\n"
            f"Host: {host}:{port}\r\n"
            f"Authorization: Bearer {token}\r\n"
            f"Content-Type: application/json\r\n"
            f"Accept: text/event-stream\r\n"
            f"Content-Length: {len(body_bytes)}\r\n"
            f"Connection: close\r\n\r\n"
        ).encode("utf-8")
        writer.write(headers + body_bytes)
        await writer.drain()

        status_line = await asyncio.wait_for(reader.readline(), timeout=timeout_s)
        parts = status_line.decode("latin1").strip().split(" ", 2)
        if len(parts) >= 2 and parts[1].isdigit():
            status_code = int(parts[1])

        is_chunked = False
        while True:
            hline = await asyncio.wait_for(reader.readline(), timeout=timeout_s)
            if hline in (b"\r\n", b"\n", b""):
                break
            if hline.lower().startswith(b"transfer-encoding:") and b"chunked" in hline.lower():
                is_chunked = True

        async def iter_lines():
            if not is_chunked:
                while True:
                    line = await asyncio.wait_for(reader.readline(), timeout=timeout_s)
                    if not line:
                        break
                    yield line
                return
            buf = b""
            while True:
                size_line = await asyncio.wait_for(reader.readline(), timeout=timeout_s)
                if not size_line:
                    break
                size_str = size_line.strip().split(b";", 1)[0]
                if not size_str:
                    continue
                chunk_len = int(size_str, 16)
                if chunk_len == 0:
                    await reader.readline()
                    break
                chunk = await asyncio.wait_for(reader.readexactly(chunk_len), timeout=timeout_s)
                await reader.readline()  # trailing CRLF
                buf += chunk
                while b"\n" in buf:
                    line, buf = buf.split(b"\n", 1)
                    yield line + b"\n"
            if buf:
                yield buf

        async for raw_line in iter_lines():
            line = raw_line.decode("utf-8", errors="ignore").strip()
            if not line.startswith("data:"):
                continue
            payload_str = line[5:].strip()
            if not payload_str or payload_str == "[DONE]":
                continue
            try:
                ev = json.loads(payload_str)
            except json.JSONDecodeError:
                continue
            now = time.perf_counter()
            events.append((now, ev))
            if abort_after_first_token and ev.get("type") == "TEXT_MESSAGE_CONTENT" and ev.get("delta"):
                break
            if ev.get("type") in ("RUN_FINISHED", "RUN_ERROR"):
                break
    except Exception as exc:
        err_msg = str(exc)
    finally:
        writer.close()
        try:
            await writer.wait_closed()
        except Exception:
            pass
    return status_code, events, err_msg


async def run_one(
    sem: asyncio.Semaphore,
    index: int,
    base_url: str,
    host: str,
    port: int,
    prompt: str,
    timeout_s: float,
) -> SampleResult:
    async with sem:
        res = SampleResult(index=index, prompt=prompt)
        try:
            token = await asyncio.to_thread(issue_visitor_token, base_url, "eval-harness-runner")
            conv_id = await asyncio.to_thread(create_conversation, base_url, token)
        except Exception as exc:
            res.error = f"setup_error: {exc}"
            return res

        t_start = time.perf_counter()
        body = json.dumps({"content": prompt}).encode("utf-8")
        status, events, err = await read_http_stream(
            host, port, f"/api/v1/visitor/conversations/{conv_id}/messages", token, body, timeout_s=timeout_s
        )
        t_end = time.perf_counter()
        res.http_status = status
        res.e2e_ms = (t_end - t_start) * 1000.0
        if err:
            res.error = err

        for ts, ev in events:
            etype = ev.get("type")
            if etype == "TEXT_MESSAGE_CONTENT":
                delta = ev.get("delta") or ""
                if delta:
                    if res.ttft_ms == 0.0:
                        res.ttft_ms = (ts - t_start) * 1000.0
                    res.delta_count += 1
                    res.char_count += len(delta)
                    res.delta_timestamps.append(ts)
            elif etype == "RUN_FINISHED":
                res.run_finished = True
                val = ev.get("value") or {}
                res.server_ttft_ms = float(val.get("ttft_ms") or 0)
                res.server_latency_ms = float(val.get("latency_ms") or 0)
            elif etype == "RUN_ERROR":
                res.error = str(ev.get("message") or "RUN_ERROR")

        if len(res.delta_timestamps) >= 2:
            span_ms = (res.delta_timestamps[-1] - res.delta_timestamps[0]) * 1000.0
            res.tpot_ms = span_ms / max(len(res.delta_timestamps) - 1, 1)
        return res


async def verify_client_disconnect(base_url: str, host: str, port: int) -> bool:
    token = await asyncio.to_thread(issue_visitor_token, base_url, "eval-harness-runner")
    conv_id = await asyncio.to_thread(create_conversation, base_url, token)
    body = json.dumps({"content": SAMPLE_PROMPTS[0]}).encode("utf-8")
    status, events, _ = await read_http_stream(
        host, port, f"/api/v1/visitor/conversations/{conv_id}/messages", token, body, abort_after_first_token=True, timeout_s=30.0
    )
    # Confirm server stays healthy immediately after intentional mid-stream client disconnect
    with urllib.request.urlopen(f"{base_url.rstrip('/')}/healthz", timeout=5) as resp:
        healthy = resp.status == 200
    saw_first_delta = any(ev.get("type") == "TEXT_MESSAGE_CONTENT" for _, ev in events)
    return status == 200 and saw_first_delta and healthy


async def main() -> None:
    parser = argparse.ArgumentParser(description="Vera SSE Streaming Agent Performance Benchmark")
    parser.add_argument("--url", default="http://127.0.0.1:8088", help="Vera API base URL")
    parser.add_argument("--concurrency", type=int, default=3, help="Concurrent SSE streams")
    parser.add_argument("--requests", type=int, default=6, help="Total streaming requests")
    parser.add_argument("--sla-ms", type=float, default=15000.0, help="Goodput E2E SLA threshold in ms")
    parser.add_argument("--timeout", type=float, default=60.0, help="Per-stream read timeout in seconds")
    args = parser.parse_args()

    parsed = urllib.parse.urlparse(args.url)
    host = parsed.hostname or "127.0.0.1"
    port = parsed.port or (443 if parsed.scheme == "https" else 80)

    print(f"=== Vera SSE Streaming Benchmark ===")
    print(f"Target: {args.url} | Concurrency: {args.concurrency} | Requests: {args.requests} | SLA: {args.sla_ms:.0f}ms\n")

    sem = asyncio.Semaphore(args.concurrency)
    t0 = time.perf_counter()
    tasks = [
        run_one(sem, i, args.url, host, port, SAMPLE_PROMPTS[i % len(SAMPLE_PROMPTS)], args.timeout)
        for i in range(args.requests)
    ]
    results = await asyncio.gather(*tasks)
    wall_s = time.perf_counter() - t0

    good = [
        r for r in results
        if r.http_status == 200 and r.run_finished and r.char_count > 0 and not r.error and r.e2e_ms <= args.sla_ms
    ]
    ttfts = [r.ttft_ms for r in results if r.ttft_ms > 0]
    srv_ttfts = [r.server_ttft_ms for r in results if r.server_ttft_ms > 0]
    e2es = [r.e2e_ms for r in results if r.e2e_ms > 0]
    tpots = [r.tpot_ms for r in results if r.tpot_ms > 0]

    for r in results:
        status_tag = "OK" if (r.http_status == 200 and r.run_finished and r.char_count > 0 and not r.error) else "FAIL"
        print(
            f"  [#{r.index+1:02d}] {status_tag:4s} | HTTP {r.http_status} | "
            f"TTFT={r.ttft_ms:6.0f}ms (srv={r.server_ttft_ms:5.0f}ms) | "
            f"TPOT={r.tpot_ms:5.1f}ms | E2E={r.e2e_ms:6.0f}ms | "
            f"chars={r.char_count:4d} | {r.prompt[:28]}"
        )
        if r.error:
            print(f"         error={r.error}")

    abort_ok = await verify_client_disconnect(args.url, host, port)

    print("\n--- Summary ---")
    print(f"  Wall Time           : {wall_s:.2f}s ({len(results)/max(wall_s,0.01):.2f} req/s)")
    print(f"  Goodput (<=SLA)     : {len(good)}/{len(results)} ({len(good)*100/max(len(results),1):.1f}%)")
    if ttfts:
        print(f"  Client TTFT         : P50={percentile(ttfts,50):.0f}ms | P95={percentile(ttfts,95):.0f}ms | P99={percentile(ttfts,99):.0f}ms")
    if srv_ttfts:
        print(f"  Server TTFT         : P50={percentile(srv_ttfts,50):.0f}ms | P95={percentile(srv_ttfts,95):.0f}ms")
    if tpots:
        print(f"  Chunk TPOT          : avg={statistics.mean(tpots):.1f}ms | P95={percentile(tpots,95):.1f}ms")
    if e2es:
        print(f"  E2E Latency         : P50={percentile(e2es,50):.0f}ms | P95={percentile(e2es,95):.0f}ms | P99={percentile(e2es,99):.0f}ms")
    print(f"  Mid-Stream Abort    : {'PASS (server healthy after client disconnect)' if abort_ok else 'FAIL'}")


if __name__ == "__main__":
    asyncio.run(main())

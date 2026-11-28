---
layout: home

hero:
  name: Vera
  text: 开源的 AI 智能客服与售后工作台框架
  tagline: 基于 Go、PostgreSQL (ParadeDB / pgvector)、Redis 与 React，把知识库检索、订单查询、退款审批与人工协同整合在同一套工作台中
  actions:
    - theme: brand
      text: 5 分钟快速开始
      link: /01-getting-started/02-quickstart
    - theme: alt
      text: 系统架构总览
      link: /02-architecture/01-overview
    - theme: alt
      text: 评测与压测数据
      link: /05-eval-and-perf/01-eval-studio

features:
  - title: 双阶段混合 RAG（实测 Recall@3 100%）
    details: 并行 ParadeDB 中文分词 BM25 + pgvector 向量召回 + Redis 向量缓存 + 可选 Cross-Encoder 重排（BAAI/bge-reranker-v2-m3），支持 PDF/DOCX/XLSX/CSV/MD 导入、结构化 FAQ、命中统计与时效过期。
  - title: 声明式多智能体 & 零沙箱安全边界
    details: 内置售前导购（仅只读工具）、全能管家、售后理赔与 VIP 尊享 4 套最小权限角色，支持热编辑 SOP Playbook；客户侧彻底禁止代码/Shell 执行沙箱。
  - title: 两级资金审批与幂等账本
    details: 退款/退货写操作先强校验订单归属（防 IDOR），≤¥500 走访客确认卡片，>¥500 强制转人工坐席审批，双键幂等账本确保 0 越权退款与 0 重复打款。
  - title: Eval Studio + 91 题开源回归集 + Langfuse
    details: 内置中英全链路 + 真实 Bitext 27K + Sierra τ-bench Retail 共 91 题评测集、硬红线门禁、4 维 LLM 裁判、pass^3 一致性检验与线上差评回流飞轮。
  - title: 流式 TTFT 观测 & SSE 断线续传
    details: 基于 AG-UI 协议的 SSE 流式输出 + Redis 断线续传缓冲，全链路埋点 TTFT / TPOT / Goodput，内置 `make bench` 一键并发流式压测与中断恢复验证。
  - title: 开箱即用独立体验空间
    details: 支持 `make seed-demo` 与公网一键隔离体验空间（独立 Workspace + 完整多轮对话样例 + 待审批单 + 工单 + A/B 评测快照 + 交互式新手向导）。
---

<script setup>
import { withBase } from 'vitepress'
const videoSrc = 'https://github.com/9Ashwin/Vera/releases/download/v0.1.0/vera-promo.mp4'
const posterSrc = withBase('/media/vera-promo-poster.jpg')
</script>

<div id="promo-video" class="vera-video-showcase">
  <div class="vera-video-head">
    <span class="vera-video-badge">PRODUCT WALKTHROUGH · 1080P LIVE DEMO</span>
    <h2>48 秒实录：完整产品功能与真实对话能力演示</h2>
    <p>涵盖混合 RAG 流式问答与政策溯源、订单工具调用与两级退款护栏、三栏坐席接管与切回 AI 双端同步，以及知识库 / 91 题评测 / 4 级 RBAC 权限管理。</p>
  </div>
  <div class="vera-video-frame">
    <video
      :src="videoSrc"
      :poster="posterSrc"
      controls
      autoplay
      muted
      loop
      playsinline
      preload="metadata"
    ></video>
  </div>
</div>

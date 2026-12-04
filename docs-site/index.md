---
layout: home

hero:
  name: Vera
  text: 开源的 AI 智能客服与售后工作台框架
  tagline: Vera 2.0 基于 ADK-Go v2 原生运行时、PostgreSQL (ParadeDB / pgvector)、Redis 与 React 19，把混合 RAG 知识库、订单核验、两级退款审批、全渠道可靠触达与人工协同整合在 Light / True-Black Dark 开放画布工作台中
  actions:
    - theme: brand
      text: 5 分钟快速开始
      link: /01-getting-started/02-quickstart
    - theme: alt
      text: ADK-Go v2 架构总览
      link: /02-architecture/01-overview
    - theme: alt
      text: 评测与压测数据
      link: /05-eval-and-perf/01-eval-studio

features:
  - title: ADK-Go v2 原生运行时与全量 PG 持久化
    details: 基于 google.golang.org/adk/v2 (v2.9.0) 构建主对话、Copilot 与裁判智能体，配套 PostgreSQL 原生 Session / Artifact / Memory 服务、单一全局 OTel + Langfuse 观测、原生 A2A v1、鉴权 /api/v1/adk/* 接口与内置 vera adk CLI。
  - title: T3 Code 风格双主题开放画布 & 运行时控制台
    details: 全面升级为极简浅色与 OLED 纯黑深色（#000）开放画布界面，支持悬浮毛玻璃输入框、紧凑 WorkLogRow 工具执行轨与 /desk/runtime 控制台（模型目录路由观测 + 渠道出站队列死信重试）。
  - title: 双阶段混合 RAG（实测 Recall@3 100%）
    details: 并行 ParadeDB 中文分词 BM25 + pgvector 向量召回 + Redis 向量缓存 + 可选 Cross-Encoder 重排（BAAI/bge-reranker-v2-m3），支持多格式文件与 SSRF 安全网页 URL 导入、结构化 FAQ、分块微调与历史回滚。
  - title: 两级资金审批、持久化围栏与密钥自动脱敏
    details: 退款/退货写操作强校验订单归属，≤¥500 走访客确认卡片，>¥500 强制坐席审批；叠加双键幂等账本、PostgreSQL 持久化围栏（runtimefence）、slog/工具自动脱敏（redact）与 AST 架构边界守卫（internal/arch）。
  - title: 全渠道统一适配与 PostgreSQL 可靠 Outbox
    details: 统一接入飞书、企业微信、微信客服、微信公众号与通用 Webhook，内置入站去重、连发防抖与 PostgreSQL 持久出站队列（Durable Outbox），支持失败退避重试与死信一键重投。
  - title: Eval Studio + 91 题开源回归集 + Langfuse 飞轮
    details: 内置中英全链路 + 真实 Bitext 27K + Sierra τ-bench Retail 共 91 题评测集、硬红线门禁、ADK 语义裁判、pass^3 一致性检验、SSE 断线续传压测与公网一键隔离体验空间。
---

<script setup>
import { withBase } from 'vitepress'
const videoSrc = 'https://github.com/9Ashwin/Vera/releases/download/v2.0.0/vera-promo-v2.mp4'
const posterSrc = withBase('/media/vera-promo-poster.jpg')
</script>

<div id="promo-video" class="vera-video-showcase">
  <div class="vera-video-head">
    <span class="vera-video-badge">VERA 2.0 · 1080P LIVE DEMO</span>
    <h2>48 秒实录：Vera 2.0 ADK 原生运行时与双主题工作台演示</h2>
    <p>涵盖 T3 Code 风格 Light / True-Black Dark 开放画布界面、混合 RAG 流式问答与政策溯源、订单工具调用与两级退款护栏、三栏坐席接管与切回 AI 双端同步，以及 /desk/runtime 运行时控制台与 91 题评测闭环。</p>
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

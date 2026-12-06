---
layout: home

hero:
  name: Vera
  text: 策略门控的交易型智能体运行时
  tagline: 面向电商售后等真实资金与履约场景的 Policy-Gated Transactional Agent Runtime — 把外置策略执行、两级审批与幂等账本、RRF 混合检索与时序记忆、单线程全渠道协同和 pass^k 评测演进整合在同一套 ADK-Go v2 原生工程体系中
  actions:
    - theme: brand
      text: 5 分钟快速开始
      link: /01-getting-started/02-quickstart
    - theme: alt
      text: v2.1.0 发布说明
      link: /07-releases/v2.1.0
    - theme: alt
      text: 评测与压测数据
      link: /05-eval-and-perf/01-eval-studio

features:
  - title: 外置策略执行与两级审批门禁
    details: 采用 Decoupled Policy Enforcement 原则将买家归属、金额上限与能力白名单（零 Shell 沙箱）建在模型外部；复合支付分账、履约超时先查态、电子发票与红冲全部受控放行，≤¥500 自助确认、>¥500 强制坐席审批。
  - title: 单调围栏、双键幂等账本与防注入隔离
    details: 工具写账本由 PostgreSQL 双键幂等状态机拦截重复打款（uncertain 状态严格禁自动重试），Spotlighting 隔离外部抓取网页与订单备注以抵御间接提示注入，runtimefence 单调代际围栏与内部密钥脱敏阻止僵尸协程脏写与凭据外泄。
  - title: RRF 混合检索与时序客户记忆
    details: 并行 ParadeDB 中文分词 BM25 + pgvector 向量召回 + RRF 倒数排名融合（实测 Recall@3 100%，低分自动触发防幻觉拒答），配套分层归档、置信度排序、冲突覆写与 30 天墓碑抑制的 Temporal Agent Memory。
  - title: 开放画布协同、单线程访客端与事务发件箱
    details: 访客 H5 / 嵌入挂件提供无切换入口的单条连续对话流（含结案分割线、发新消息自动抢占与卡片终态锁定）；三栏坐席台支持热转接交接包、内部备注隔离与事件驱动 ACD 派单，外部 IM 由 PostgreSQL 持久 Transactional Outbox 保障必达与死信重投。
  - title: pass^k 一致性评测与演进式剧本
    details: 内置 8 套 199 题中英与开源基准（τ-bench、Bitext 27K、SOP-Maze、VitaBench、ABCD 等）、26 场景 pass^3 门禁与 Safe Mock Replay，通过毒丸校准与留出集门控对可编辑 SOP 剧本做增量演进（ACE Evolving Playbooks）并无缝接入 Langfuse OTLP。
  - title: ADK-Go v2 原生运行时与架构适应度守卫
    details: 基于 google.golang.org/adk/v2 (v2.9.0) + PostgreSQL + Redis 构建并暴露 A2A v1 与 /desk/runtime 运维控制面；全仓由 internal/arch Go AST 测试、sqlc 护栏与 i18n 棘轮构成 Architectural Fitness Functions，持续守卫分层与安全红线。
---

<script setup>
import { withBase } from 'vitepress'
const videoSrc = 'https://github.com/9Ashwin/Vera/releases/download/v2.1.0/vera-promo.mp4'
const posterSrc = withBase('/media/vera-promo-poster.jpg')
</script>

<div id="promo-video" class="vera-video-showcase">
  <div class="vera-video-head">
    <span class="vera-video-badge">VERA · 1080P PRODUCT WALKTHROUGH</span>
    <h2>88 秒实拍：看 Vera 如何把电商售后直接办妥</h2>
    <p>从商店自助查询多包裹拆单物流与一键开具电子普票，到大额退款自动拦截转人工审批、坐席一屏零断层接管与 60 秒隐私脱敏审计，再到运营自主调整售后流程与上线前模拟质检，完整呈现真实售后闭环。</p>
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

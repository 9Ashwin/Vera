import { withMermaid } from 'vitepress-plugin-mermaid'

export default withMermaid({
  title: 'Vera',
  titleTemplate: ':title · Vera 文档',
  description: '策略门控的交易型智能体运行时（Policy-Gated Transactional Agent Runtime）— 为电商与售后场景提供外置策略审批、幂等账本、混合 RAG 与 pass^k 评测演进',
  lang: 'zh-CN',
  base: process.env.DOCS_BASE || '/Vera/',
  cleanUrls: true,
  lastUpdated: true,

  head: [
    ['meta', { name: 'theme-color', content: '#17253d' }],
    ['link', { rel: 'icon', type: 'image/png', href: '/icons/vera-icon.png' }],
  ],

  themeConfig: {
    logo: '/icons/vera-icon.png',
    siteTitle: 'Vera',
    nav: [
      { text: '快速开始', link: '/01-getting-started/01-introduction' },
      { text: '系统架构', link: '/02-architecture/01-overview' },
      { text: '核心功能', link: '/03-features/01-overview' },
      { text: 'API 参考', link: '/04-api/01-api-overview' },
      { text: '评测与性能', link: '/05-eval-and-perf/01-eval-studio' },
      { text: '开发指南', link: '/06-development/01-dev-guide' },
      { text: 'v2.5.0', link: '/07-releases/v2.5.0' },
    ],

    sidebar: [
      {
        text: '快速开始',
        items: [
          { text: '项目介绍与定位', link: '/01-getting-started/01-introduction' },
          { text: '5 分钟本地部署与体验', link: '/01-getting-started/02-quickstart' },
          { text: '配置详解与公网部署', link: '/01-getting-started/03-configuration' },
          { text: '常见问题与排障 FAQ', link: '/01-getting-started/04-troubleshooting' },
        ],
      },
      {
        text: '系统架构',
        items: [
          { text: '总体架构与工程边界', link: '/02-architecture/01-overview' },
          { text: '双阶段混合 RAG 与知识库', link: '/02-architecture/02-rag-and-knowledge' },
        ],
      },
      {
        text: '核心功能',
        items: [
          { text: '产品全景与界面导览', link: '/03-features/01-overview' },
          { text: '安全护栏、两级审批与幂等账本', link: '/03-features/02-guardrails-and-approvals' },
        ],
      },
      {
        text: 'API 与集成',
        items: [
          { text: 'REST / AG-UI SSE 接口参考', link: '/04-api/01-api-overview' },
          { text: '挂件嵌入、多渠道与电商接入', link: '/04-api/02-integrations' },
        ],
      },
      {
        text: '评测、观测与性能',
        items: [
          { text: 'Eval Studio、开源数据集与 Langfuse 飞轮', link: '/05-eval-and-perf/01-eval-studio' },
          { text: '流式 TTFT 观测与 SSE 并发压测', link: '/05-eval-and-perf/02-performance-benchmark' },
          { text: 'v2.1 真实模型评测与消融报告', link: '/05-eval-and-perf/03-benchmark-report' },
        ],
      },
      {
        text: '开发与规范',
        items: [
          { text: '本地开发、sqlc 护栏与 CI 门禁', link: '/06-development/01-dev-guide' },
        ],
      },
      {
        text: '版本发布',
        items: [
          { text: 'v2.5.0 发布说明', link: '/07-releases/v2.5.0' },
          { text: 'v2.4.1 发布说明', link: '/07-releases/v2.4.1' },
          { text: 'v2.4.0 发布说明', link: '/07-releases/v2.4.0' },
          { text: 'v2.3.0 发布说明', link: '/07-releases/v2.3.0' },
          { text: 'v2.1.0 发布说明', link: '/07-releases/v2.1.0' },
          { text: 'v2.0.0 发布说明', link: '/07-releases/v2.0.0' },
          { text: 'v0.2.0 发布说明', link: '/07-releases/v0.2.0' },
          { text: 'v0.1.0 发布说明', link: '/07-releases/v0.1.0' },
        ],
      },
    ],

    search: {
      provider: 'local',
      options: {
        translations: {
          button: { buttonText: '搜索文档', buttonAriaLabel: '搜索文档' },
          modal: {
            noResultsText: '未找到相关内容',
            resetButtonTitle: '清除搜索条件',
            footer: { selectText: '选择', navigateText: '切换', closeText: '关闭' },
          },
        },
      },
    },

    outline: {
      level: [2, 3],
      label: '本页目录',
    },

    docFooter: {
      prev: '上一篇',
      next: '下一篇',
    },

    socialLinks: [
      { icon: 'github', link: 'https://github.com/9Ashwin/Vera' },
    ],

    footer: {
      message: 'Released under the MIT License.',
      copyright: 'Copyright © 2026 Vera Contributors',
    },
  },
})

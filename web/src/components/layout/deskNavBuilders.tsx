import type { NavigateFunction } from 'react-router-dom'
import {
  Activity,
  BarChart3,
  BookOpen,
  ClipboardList,
  Compass,
  FlaskConical,
  Globe,
  Inbox,
  MessageCircle,
  Moon,
  Settings,
  ShieldCheck,
  SlidersHorizontal,
  Sun,
  type LucideIcon,
} from 'lucide-react'
import type { Locale, MessageKey } from '@/i18n'
import { getVisitorPortalUrl } from '@/lib/portal'
import type { DeskPreferences } from '@/lib/prefs'
import type { CommandPaletteItem } from '@vera/ui'

type TranslateFn = (key: MessageKey, params?: Record<string, string | number>) => string

export interface DeskNavItem {
  to: string
  label: string
  icon: LucideIcon
  end?: boolean
  badge?: number
  tour: string
}

export interface DeskNavGroup {
  id: string
  label: string
  items: DeskNavItem[]
}

export function buildDeskNavGroups(
  isAdmin: boolean,
  pendingApprovals: number,
  t: TranslateFn,
): DeskNavGroup[] {
  return [
    {
      id: 'operations',
      label: t('nav.groupOperations'),
      items: [
        { to: '/desk', label: t('nav.inbox'), icon: Inbox, end: true, tour: 'nav-inbox' },
        { to: '/desk/tickets', label: t('nav.tickets'), icon: ClipboardList, tour: 'nav-tickets' },
        {
          to: '/desk/approvals',
          label: t('nav.approvals'),
          icon: ShieldCheck,
          badge: pendingApprovals,
          tour: 'nav-approvals',
        },
      ],
    },
    {
      id: 'intelligence',
      label: t('nav.groupIntelligence'),
      items: [
        { to: '/desk/knowledge', label: t('nav.knowledge'), icon: BookOpen, tour: 'nav-knowledge' },
        ...(isAdmin
          ? [{ to: '/desk/evals', label: t('nav.evalStudio'), icon: FlaskConical, tour: 'nav-evals' }]
          : []),
        { to: '/desk/metrics', label: t('nav.metricsQa'), icon: BarChart3, tour: 'nav-metrics' },
      ],
    },
    {
      id: 'platform',
      label: t('nav.groupPlatform'),
      items: [
        ...(isAdmin
          ? [{ to: '/desk/runtime', label: t('nav.runtime'), icon: Activity, tour: 'nav-runtime' }]
          : []),
        { to: '/desk/settings', label: t('nav.settings'), icon: Settings, tour: 'nav-settings' },
      ],
    },
  ]
}

export function buildDeskCommandItems({
  isAdmin,
  locale,
  workspaceSlug,
  theme,
  prefs,
  t,
  navigate,
  openOnboarding,
  toggleTheme,
  toggleLocale,
  updatePref,
}: {
  isAdmin: boolean
  locale: Locale
  workspaceSlug?: string
  theme: 'light' | 'dark'
  prefs: DeskPreferences
  t: TranslateFn
  navigate: NavigateFunction
  openOnboarding: () => void
  toggleTheme: () => void
  toggleLocale: () => void
  updatePref: <K extends keyof DeskPreferences>(key: K, value: DeskPreferences[K]) => void
}): CommandPaletteItem[] {
  return [
    {
      id: 'nav-inbox',
      label: t('nav.inbox'),
      hint: t('layout.cmdHintInbox'),
      group: t('layout.cmdGroupNav'),
      keywords: 'inbox chat conversations 会话',
      icon: <Inbox className="h-4 w-4" />,
      onSelect: () => navigate('/desk'),
    },
    {
      id: 'nav-tickets',
      label: t('nav.tickets'),
      hint: t('layout.cmdHintTickets'),
      group: t('layout.cmdGroupNav'),
      keywords: 'tickets sla 工单',
      icon: <ClipboardList className="h-4 w-4" />,
      onSelect: () => navigate('/desk/tickets'),
    },
    {
      id: 'nav-approvals',
      label: t('nav.approvals'),
      hint: t('layout.cmdHintApprovals'),
      group: t('layout.cmdGroupNav'),
      keywords: 'approvals refund 审批',
      icon: <ShieldCheck className="h-4 w-4" />,
      onSelect: () => navigate('/desk/approvals'),
    },
    {
      id: 'nav-knowledge',
      label: t('nav.knowledge'),
      hint: t('layout.cmdHintKnowledge'),
      group: t('layout.cmdGroupNav'),
      keywords: 'knowledge rag faq mining 知识库 挖掘',
      icon: <BookOpen className="h-4 w-4" />,
      onSelect: () => navigate('/desk/knowledge'),
    },
    ...(isAdmin
      ? [
          {
            id: 'nav-evals',
            label: t('nav.evalStudio'),
            hint: t('layout.cmdHintEvals'),
            group: t('layout.cmdGroupQuality'),
            keywords: 'evals benchmark 评测',
            icon: <FlaskConical className="h-4 w-4" />,
            onSelect: () => navigate('/desk/evals'),
          },
        ]
      : []),
    {
      id: 'nav-metrics',
      label: t('layout.cmdMetricsLabel'),
      hint: t('layout.cmdHintMetrics'),
      group: t('layout.cmdGroupQuality'),
      keywords: 'metrics qa inspection 指标 质检',
      icon: <BarChart3 className="h-4 w-4" />,
      onSelect: () => navigate('/desk/metrics'),
    },
    ...(isAdmin
      ? [
          {
            id: 'nav-runtime',
            label: t('nav.runtime'),
            hint: t('layout.cmdHintRuntime'),
            group: t('layout.cmdGroupSystem'),
            keywords: 'runtime models catalog outbox adk a2a channels 运行态 模型 投递 渠道',
            icon: <Activity className="h-4 w-4" />,
            onSelect: () => navigate('/desk/runtime'),
          },
        ]
      : []),
    {
      id: 'nav-settings',
      label: t('nav.settings'),
      hint: t('layout.cmdHintSettings'),
      group: t('layout.cmdGroupSystem'),
      keywords: 'settings preferences language 设置',
      icon: <Settings className="h-4 w-4" />,
      onSelect: () => navigate('/desk/settings'),
    },
    {
      id: 'nav-onboarding',
      label: t('onboarding.title'),
      hint: t('nav.guide'),
      group: t('layout.cmdGroupSystem'),
      keywords: 'onboarding guide quickstart 新手 引导',
      icon: <Compass className="h-4 w-4" />,
      onSelect: openOnboarding,
    },
    {
      id: 'act-visitor',
      label: t('nav.switchToVisitor'),
      hint: t('layout.cmdHintVisitor'),
      group: t('layout.cmdGroupPortal'),
      keywords: 'visitor portal h5 widget 访客端',
      icon: <MessageCircle className="h-4 w-4" />,
      onSelect: () => {
        window.location.href = getVisitorPortalUrl(locale, workspaceSlug)
      },
    },
    {
      id: 'act-theme',
      label: theme === 'dark' ? t('common.themeLight') : t('common.themeDark'),
      hint: t('common.toggleTheme'),
      group: t('layout.cmdGroupPrefs'),
      keywords: 'theme dark light appearance 主题 深色 浅色',
      icon: theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />,
      onSelect: toggleTheme,
    },
    {
      id: 'act-lang',
      label: t('layout.cmdSwitchLang'),
      hint: t('layout.cmdHintLang'),
      group: t('layout.cmdGroupPrefs'),
      keywords: 'language locale i18n english 中文',
      icon: <Globe className="h-4 w-4" />,
      onSelect: toggleLocale,
    },
    {
      id: 'act-minimap',
      label: prefs.showTimelineMinimap ? t('layout.cmdMinimapOff') : t('layout.cmdMinimapOn'),
      hint: t('layout.cmdHintMinimap'),
      group: t('layout.cmdGroupPrefs'),
      keywords: 'timeline minimap 时间线',
      icon: <SlidersHorizontal className="h-4 w-4" />,
      onSelect: () => updatePref('showTimelineMinimap', !prefs.showTimelineMinimap),
    },
    {
      id: 'act-density',
      label:
        prefs.density === 'compact'
          ? t('layout.cmdDensityComfortable')
          : t('layout.cmdDensityCompact'),
      hint: t('layout.cmdHintDensity'),
      group: t('layout.cmdGroupPrefs'),
      keywords: 'density compact comfortable 密度',
      icon: <SlidersHorizontal className="h-4 w-4" />,
      onSelect: () => updatePref('density', prefs.density === 'compact' ? 'comfortable' : 'compact'),
    },
  ]
}

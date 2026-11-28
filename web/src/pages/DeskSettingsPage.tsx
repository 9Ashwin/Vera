import { useCallback, useEffect, useState } from 'react'
import { useOutletContext } from 'react-router-dom'
import {
  Check,
  Clock,
  Copy,
  Globe,
  Play,
  Plug,
  Plus,
  Save,
  Send,
  Settings,
  Sliders,
  Sparkles,
  Trash2,
  Zap,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import type {
  AutomationRule,
  ChannelRecord,
  MCPServerConfig,
  Principal,
  WorkspaceSettings,
} from '@/lib/types'
import { cn, formatTime } from '@/components/ui'

type SettingsTab = 'policy' | 'channels' | 'tools' | 'automations'

const COLOR_SWATCHES = ['#4F46E5', '#18181B', '#2563EB', '#7C3AED', '#E11D48', '#D97706']

const CHANNEL_KIND_OPTIONS: Array<{ value: ChannelRecord['kind']; label: string; desc: string }> = [
  { value: 'wecom', label: '企业微信', desc: '接收企微客服与群机器人咨询' },
  { value: 'feishu', label: '飞书', desc: '支持飞书事件回调与自动回复' },
  { value: 'wechat_mp', label: '微信公众号', desc: '接入公众号粉丝消息并同步坐席台' },
  { value: 'webhook', label: '自定义回调渠道', desc: '对接自有 App、小程序或第三方商城' },
]

export function DeskSettingsPage() {
  const { token, operator } = useOutletContext<{ token: string; operator: Principal | null }>()
  const isAdmin = operator?.role === 'admin'

  const [tab, setTab] = useState<SettingsTab>('policy')
  const [settings, setSettings] = useState<WorkspaceSettings | null>(null)
  const [workspaceSlug, setWorkspaceSlug] = useState('default')
  const [apiKeyInput, setApiKeyInput] = useState('')
  const [promptsText, setPromptsText] = useState('')

  const [channels, setChannels] = useState<ChannelRecord[]>([])
  const [automations, setAutomations] = useState<AutomationRule[]>([])

  const [saving, setSaving] = useState(false)
  const [notice, setNotice] = useState<string | null>(null)
  const [errorMsg, setErrorMsg] = useState<string | null>(null)
  const [modelProbe, setModelProbe] = useState<{ ok: boolean; message: string } | null>(null)
  const [testingModel, setTestingModel] = useState(false)
  const [copiedSnippet, setCopiedSnippet] = useState(false)

  // New Channel Form
  const [newChKind, setNewChKind] = useState<ChannelRecord['kind']>('feishu')
  const [newChName, setNewChName] = useState('')
  const [simResult, setSimResult] = useState<{ channelId: string; reply: string } | null>(null)
  const [simulatingId, setSimulatingId] = useState<string | null>(null)

  // New External Tool Form
  const [newToolName, setNewToolName] = useState('')
  const [newToolEndpoint, setNewToolEndpoint] = useState('')
  const [newToolDesc, setNewToolDesc] = useState('')
  const [toolProbeMap, setToolProbeMap] = useState<Record<string, { ok: boolean; message: string }>>({})

  // Automation running state
  const [runningRuleId, setRunningRuleId] = useState<string | null>(null)

  const refreshAll = useCallback(async () => {
    if (!token) return
    const [setRes, chList, autoList] = await Promise.all([
      deskApi.getSettings(token),
      deskApi.listChannels(token),
      deskApi.listAutomations(token),
    ])
    setSettings(setRes.settings)
    setWorkspaceSlug(setRes.workspace_slug || 'default')
    setPromptsText((setRes.settings.quick_prompts ?? []).join('\n'))
    setChannels(chList)
    setAutomations(autoList)
  }, [token])

  useEffect(() => {
    void refreshAll()
  }, [refreshAll])

  const handleSaveSettings = async (overrideServers?: MCPServerConfig[]) => {
    if (!token || !settings || saving) return
    setSaving(true)
    setErrorMsg(null)
    try {
      const quickPrompts = promptsText
        .split('\n')
        .map((s) => s.trim())
        .filter(Boolean)
      const res = await deskApi.updateSettings(token, {
        brand_name: settings.brand_name,
        primary_color: settings.primary_color,
        welcome_message: settings.welcome_message,
        quick_prompts: quickPrompts,
        refund_auto_limit_cny: settings.refund_auto_limit_cny,
        system_prompt: settings.system_prompt,
        primary_model: settings.primary_model,
        vision_model: settings.vision_model,
        embedding_model: settings.embedding_model,
        llm_base_url: settings.llm_base_url,
        llm_api_key: apiKeyInput.trim() || undefined,
        widget_enabled: settings.widget_enabled,
        widget_position: settings.widget_position,
        mcp_servers: overrideServers ?? settings.mcp_servers ?? [],
      })
      setSettings(res.settings)
      setApiKeyInput('')
      setNotice('配置已保存并立即生效')
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : '保存失败')
    } finally {
      setSaving(false)
    }
  }

  const handleTestModel = async () => {
    if (!token || !settings) return
    setTestingModel(true)
    setModelProbe(null)
    try {
      const res = await deskApi.testModelConnection(token, {
        llm_base_url: settings.llm_base_url,
        llm_api_key: apiKeyInput.trim() || undefined,
        primary_model: settings.primary_model,
      })
      setModelProbe({ ok: res.ok, message: res.message })
    } catch (err: unknown) {
      setModelProbe({ ok: false, message: err instanceof Error ? err.message : '连接测试失败' })
    } finally {
      setTestingModel(false)
    }
  }

  const handleCreateChannel = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!token || !newChName.trim()) return
    await deskApi.createChannel(token, { kind: newChKind, name: newChName.trim() })
    setNewChName('')
    setNotice('已新增消息接入渠道')
    await refreshAll()
  }

  const handleSimulateInbound = async (ch: ChannelRecord) => {
    setSimulatingId(ch.id)
    setSimResult(null)
    try {
      const res = await deskApi.simulateChannelMessage(ch.id, ch.webhook_secret, {
        user_id: `${ch.kind}-demo-01`,
        user_name: `${channelLabel(ch.kind)}访客`,
        text: '请问退货运费险怎么赔付？',
      })
      setSimResult({ channelId: ch.id, reply: res.reply || '已成功接收并创建会话' })
      setNotice(`已通过「${ch.name}」模拟进线，可前往「会话」页查看带渠道标签的记录`)
      await refreshAll()
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : '模拟进线失败')
    } finally {
      setSimulatingId(null)
    }
  }

  const handleAddExternalTool = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!settings || !newToolName.trim() || !newToolEndpoint.trim()) return
    const next: MCPServerConfig[] = [
      ...(settings.mcp_servers ?? []),
      {
        id: `tool-${Date.now().toString(36)}`,
        name: newToolName.trim(),
        endpoint: newToolEndpoint.trim(),
        description: newToolDesc.trim() || '外部业务扩展服务',
        enabled: true,
      },
    ]
    setNewToolName('')
    setNewToolEndpoint('')
    setNewToolDesc('')
    await handleSaveSettings(next)
  }

  const handleTestTool = async (tool: MCPServerConfig) => {
    if (!token) return
    const res = await deskApi.testToolServer(token, tool.endpoint)
    setToolProbeMap((prev) => ({ ...prev, [tool.id]: { ok: res.ok, message: res.message } }))
  }

  const handleToggleAutomation = async (rule: AutomationRule) => {
    if (!token) return
    await deskApi.toggleAutomation(token, rule.id, !rule.enabled)
    await refreshAll()
  }

  const handleRunAutomationNow = async (rule: AutomationRule) => {
    if (!token) return
    setRunningRuleId(rule.id)
    try {
      const updated = await deskApi.runAutomationNow(token, rule.id)
      setAutomations((prev) => prev.map((r) => (r.id === updated.id ? updated : r)))
      setNotice(`已执行「${rule.name}」：${updated.last_summary}`)
    } finally {
      setRunningRuleId(null)
    }
  }

  const apiOrigin =
    typeof window !== 'undefined' ? window.location.origin.replace(':5174', ':8088') : 'http://127.0.0.1:8088'
  const widgetSnippet = `<script src="${apiOrigin}/widget.js?workspace=${workspaceSlug}" async></script>`

  const copyWidgetSnippet = async () => {
    try {
      await navigator.clipboard.writeText(widgetSnippet)
      setCopiedSnippet(true)
      setTimeout(() => setCopiedSnippet(false), 1600)
    } catch {
      // ignore
    }
  }

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-[#F8F8FA]">
      <header className="border-b border-zinc-200/80 bg-white px-6 py-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="flex items-center gap-2 text-base font-semibold tracking-tight text-zinc-900">
              <Settings className="h-5 w-5 text-indigo-600" />
              系统设置与渠道中心
            </h1>
            <p className="mt-0.5 text-xs text-zinc-500">
              可视化配置模型服务、退款审核限额、网站悬浮挂件、多渠道接入、外部工具与自动巡检任务
            </p>
          </div>
          {isAdmin && (tab === 'policy' || tab === 'channels') && (
            <button
              type="button"
              disabled={saving || !settings}
              onClick={() => void handleSaveSettings()}
              className="inline-flex items-center gap-1.5 rounded-xl bg-zinc-900 px-4 py-2 text-xs font-medium text-white hover:bg-zinc-800 disabled:opacity-40"
            >
              <Save className="h-3.5 w-3.5" />
              {saving ? '保存中...' : '保存配置'}
            </button>
          )}
        </div>

        <div className="mt-4 flex flex-wrap items-center gap-1.5">
          {[
            { id: 'policy' as const, label: '模型与客服策略', icon: Sliders },
            { id: 'channels' as const, label: '渠道与网站挂件', icon: Globe },
            { id: 'tools' as const, label: '外部工具接入', icon: Plug },
            { id: 'automations' as const, label: '自动化与定时任务', icon: Zap },
          ].map((t) => {
            const Icon = t.icon
            return (
              <button
                key={t.id}
                type="button"
                onClick={() => setTab(t.id)}
                className={cn(
                  'inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-medium transition-colors',
                  tab === t.id
                    ? 'bg-zinc-900 text-white'
                    : 'bg-zinc-100 text-zinc-600 hover:bg-zinc-200',
                )}
              >
                <Icon className="h-3.5 w-3.5" />
                {t.label}
              </button>
            )
          })}
        </div>
      </header>

      {(notice || errorMsg) && (
        <div
          className={cn(
            'flex items-center justify-between border-b px-6 py-2 text-xs',
            errorMsg
              ? 'border-rose-200 bg-rose-50 text-rose-800'
              : 'border-indigo-200 bg-indigo-50/70 text-indigo-900',
          )}
        >
          <span>{errorMsg || notice}</span>
          <button
            type="button"
            onClick={() => {
              setNotice(null)
              setErrorMsg(null)
            }}
            className="text-zinc-500 hover:text-zinc-900"
          >
            关闭
          </button>
        </div>
      )}

      <div className="flex-1 overflow-y-auto p-6">
        <div className="mx-auto max-w-4xl space-y-5">
          {/* TAB 1: Model & Support Policy */}
          {tab === 'policy' && settings && (
            <>
              <section className="rounded-2xl border border-zinc-200/80 bg-white p-5 shadow-2xs">
                <div className="flex items-center justify-between">
                  <div>
                    <h2 className="text-sm font-semibold text-zinc-900">智能模型连接</h2>
                    <p className="mt-0.5 text-xs text-zinc-500">
                      配置主对话模型、图片视觉识别模型与语义检索模型，支持一键测试连通性
                    </p>
                  </div>
                  <button
                    type="button"
                    disabled={testingModel}
                    onClick={() => void handleTestModel()}
                    className="inline-flex items-center gap-1.5 rounded-xl border border-zinc-200 bg-white px-3 py-1.5 text-xs font-medium text-zinc-700 hover:bg-zinc-50"
                  >
                    <Sparkles className="h-3.5 w-3.5 text-indigo-600" />
                    {testingModel ? '测试中...' : '测试模型连接'}
                  </button>
                </div>

                {modelProbe && (
                  <div
                    className={cn(
                      'mt-3 rounded-xl px-3 py-2 text-xs',
                      modelProbe.ok ? 'bg-emerald-50 text-emerald-800' : 'bg-rose-50 text-rose-800',
                    )}
                  >
                    {modelProbe.message}
                  </div>
                )}

                <div className="mt-4 grid gap-4 sm:grid-cols-2">
                  <div>
                    <label className="mb-1 block text-xs font-medium text-zinc-600">服务接口地址</label>
                    <input
                      value={settings.llm_base_url}
                      onChange={(e) => setSettings({ ...settings, llm_base_url: e.target.value })}
                      className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-2 text-xs focus:border-indigo-400 focus:bg-white focus:outline-none"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-xs font-medium text-zinc-600">
                      访问密钥（{settings.has_api_key ? '已配置，留空保持不变' : '未配置'}）
                    </label>
                    <input
                      type="password"
                      value={apiKeyInput}
                      onChange={(e) => setApiKeyInput(e.target.value)}
                      placeholder="输入新密钥以覆盖"
                      className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-2 text-xs focus:border-indigo-400 focus:bg-white focus:outline-none"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-xs font-medium text-zinc-600">主对话模型</label>
                    <input
                      value={settings.primary_model}
                      onChange={(e) => setSettings({ ...settings, primary_model: e.target.value })}
                      className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-2 text-xs focus:border-indigo-400 focus:bg-white focus:outline-none"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-xs font-medium text-zinc-600">图片核验视觉模型</label>
                    <input
                      value={settings.vision_model}
                      onChange={(e) => setSettings({ ...settings, vision_model: e.target.value })}
                      placeholder="用于识别商品破损照、面单与发票"
                      className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-2 text-xs focus:border-indigo-400 focus:bg-white focus:outline-none"
                    />
                  </div>
                </div>
              </section>

              <section className="rounded-2xl border border-zinc-200/80 bg-white p-5 shadow-2xs">
                <h2 className="text-sm font-semibold text-zinc-900">售后风控与客服人设</h2>
                <div className="mt-4 grid gap-4 sm:grid-cols-2">
                  <div>
                    <label className="mb-1 block text-xs font-medium text-zinc-600">店铺品牌名称</label>
                    <input
                      value={settings.brand_name}
                      onChange={(e) => setSettings({ ...settings, brand_name: e.target.value })}
                      className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-2 text-xs focus:border-indigo-400 focus:bg-white focus:outline-none"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-xs font-medium text-zinc-600">
                      客户自助确认退款限额（元，超过此金额必须人工坐席审批）
                    </label>
                    <input
                      type="number"
                      min={1}
                      value={settings.refund_auto_limit_cny}
                      onChange={(e) =>
                        setSettings({ ...settings, refund_auto_limit_cny: Number(e.target.value) || 500 })
                      }
                      className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-2 text-xs focus:border-indigo-400 focus:bg-white focus:outline-none"
                    />
                  </div>
                </div>
                <div className="mt-4">
                  <label className="mb-1 block text-xs font-medium text-zinc-600">
                    自定义客服接待规范与回复风格（留空则使用默认售后规范）
                  </label>
                  <textarea
                    rows={4}
                    value={settings.system_prompt}
                    onChange={(e) => setSettings({ ...settings, system_prompt: e.target.value })}
                    placeholder="例如：语气亲切简洁，优先给出明确结论与办理步骤；遇到破损照片请安抚客户并核实订单后提出补发或退款方案..."
                    className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 p-3 text-xs leading-relaxed focus:border-indigo-400 focus:bg-white focus:outline-none"
                  />
                </div>
              </section>
            </>
          )}

          {/* TAB 2: Embed Widget & Multi-Channel */}
          {tab === 'channels' && settings && (
            <>
              <section className="rounded-2xl border border-zinc-200/80 bg-white p-5 shadow-2xs">
                <div className="flex items-center justify-between">
                  <div>
                    <h2 className="text-sm font-semibold text-zinc-900">官网悬浮客服挂件</h2>
                    <p className="mt-0.5 text-xs text-zinc-500">
                      将一行脚本复制到企业官网或商城页面，即可在右下角/左下角展示品牌客服浮窗
                    </p>
                  </div>
                  <label className="inline-flex items-center gap-2 text-xs font-medium text-zinc-700">
                    <input
                      type="checkbox"
                      checked={settings.widget_enabled}
                      onChange={(e) => setSettings({ ...settings, widget_enabled: e.target.checked })}
                    />
                    启用挂件
                  </label>
                </div>

                <div className="mt-4 grid gap-4 sm:grid-cols-2">
                  <div>
                    <label className="mb-1.5 block text-xs font-medium text-zinc-600">挂件主题色</label>
                    <div className="flex items-center gap-2">
                      {COLOR_SWATCHES.map((c) => (
                        <button
                          key={c}
                          type="button"
                          onClick={() => setSettings({ ...settings, primary_color: c })}
                          className={cn(
                            'h-7 w-7 rounded-full border-2 transition',
                            settings.primary_color === c ? 'scale-110 border-zinc-900' : 'border-transparent',
                          )}
                          style={{ backgroundColor: c }}
                        />
                      ))}
                    </div>
                  </div>
                  <div>
                    <label className="mb-1.5 block text-xs font-medium text-zinc-600">悬浮球位置</label>
                    <div className="flex gap-2">
                      {[
                        { id: 'bottom-right' as const, label: '页面右下角' },
                        { id: 'bottom-left' as const, label: '页面左下角' },
                      ].map((pos) => (
                        <button
                          key={pos.id}
                          type="button"
                          onClick={() => setSettings({ ...settings, widget_position: pos.id })}
                          className={cn(
                            'rounded-xl border px-3 py-1.5 text-xs font-medium',
                            settings.widget_position === pos.id
                              ? 'border-indigo-500 bg-indigo-50 text-indigo-700'
                              : 'border-zinc-200 text-zinc-600',
                          )}
                        >
                          {pos.label}
                        </button>
                      ))}
                    </div>
                  </div>
                </div>

                <div className="mt-4 grid gap-4 sm:grid-cols-2">
                  <div>
                    <label className="mb-1 block text-xs font-medium text-zinc-600">进线欢迎语</label>
                    <textarea
                      rows={3}
                      value={settings.welcome_message}
                      onChange={(e) => setSettings({ ...settings, welcome_message: e.target.value })}
                      className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 p-2.5 text-xs focus:border-indigo-400 focus:bg-white focus:outline-none"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-xs font-medium text-zinc-600">
                      默认快捷提问（每行一条）
                    </label>
                    <textarea
                      rows={3}
                      value={promptsText}
                      onChange={(e) => setPromptsText(e.target.value)}
                      className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 p-2.5 text-xs focus:border-indigo-400 focus:bg-white focus:outline-none"
                    />
                  </div>
                </div>

                {/* Embed Snippet Box */}
                <div className="mt-4 rounded-xl border border-zinc-200 bg-zinc-50 p-3.5">
                  <div className="flex items-center justify-between">
                    <span className="text-xs font-semibold text-zinc-800">网站一键嵌入代码</span>
                    <button
                      type="button"
                      onClick={() => void copyWidgetSnippet()}
                      className="inline-flex items-center gap-1 rounded-lg bg-zinc-900 px-2.5 py-1 text-[11px] font-medium text-white hover:bg-zinc-800"
                    >
                      {copiedSnippet ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
                      {copiedSnippet ? '已复制' : '复制代码'}
                    </button>
                  </div>
                  <pre className="mt-2 overflow-x-auto rounded-lg bg-zinc-900 p-2.5 font-mono text-[11px] text-zinc-100">
                    {widgetSnippet}
                  </pre>
                  <p className="mt-2 text-[11px] text-zinc-500">
                    嵌入后页面自动获得全局方法：<span className="font-mono text-zinc-700">window.RelayDesk.open()</span>、
                    <span className="font-mono text-zinc-700">sendProductCard(card)</span>、
                    <span className="font-mono text-zinc-700">requestHuman()</span>。
                  </p>
                </div>
              </section>

              {/* Multi-Channel Adapter Manager */}
              <section className="rounded-2xl border border-zinc-200/80 bg-white p-5 shadow-2xs">
                <h2 className="text-sm font-semibold text-zinc-900">全渠道消息接入</h2>
                <p className="mt-0.5 text-xs text-zinc-500">
                  统一承接企业微信、飞书、微信公众号及自有商城消息，全部汇聚至坐席台统一接待
                </p>

                {isAdmin && (
                  <form onSubmit={(e) => void handleCreateChannel(e)} className="mt-4 flex flex-wrap gap-2">
                    <select
                      value={newChKind}
                      onChange={(e) => setNewChKind(e.target.value as ChannelRecord['kind'])}
                      className="rounded-xl border border-zinc-200 bg-white px-3 py-2 text-xs text-zinc-800"
                    >
                      {CHANNEL_KIND_OPTIONS.map((opt) => (
                        <option key={opt.value} value={opt.value}>
                          {opt.label}
                        </option>
                      ))}
                    </select>
                    <input
                      value={newChName}
                      onChange={(e) => setNewChName(e.target.value)}
                      placeholder="渠道备注名称（如：飞书售后机器人）"
                      className="min-w-[200px] flex-1 rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-2 text-xs focus:border-indigo-400 focus:bg-white focus:outline-none"
                    />
                    <button
                      type="submit"
                      disabled={!newChName.trim()}
                      className="inline-flex items-center gap-1 rounded-xl bg-zinc-900 px-3.5 py-2 text-xs font-medium text-white hover:bg-zinc-800 disabled:opacity-40"
                    >
                      <Plus className="h-3.5 w-3.5" />
                      添加渠道
                    </button>
                  </form>
                )}

                <div className="mt-4 divide-y divide-zinc-100 rounded-xl border border-zinc-200/80">
                  {channels.map((ch) => (
                    <div key={ch.id} className="p-3.5">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="flex items-center gap-2">
                          <span className="rounded-full bg-indigo-50 px-2.5 py-0.5 text-[11px] font-medium text-indigo-700">
                            {channelLabel(ch.kind)}
                          </span>
                          <span className="text-xs font-semibold text-zinc-900">{ch.name}</span>
                          <span
                            className={cn(
                              'rounded-full px-2 py-0.5 text-[10px] font-medium',
                              ch.status === 'active'
                                ? 'bg-emerald-50 text-emerald-700'
                                : 'bg-zinc-100 text-zinc-500',
                            )}
                          >
                            {ch.status === 'active' ? '运行中' : '已暂停'}
                          </span>
                        </div>
                        <div className="flex items-center gap-1.5">
                          <button
                            type="button"
                            disabled={simulatingId === ch.id}
                            onClick={() => void handleSimulateInbound(ch)}
                            className="inline-flex items-center gap-1 rounded-lg border border-indigo-200 bg-indigo-50 px-2.5 py-1 text-[11px] font-medium text-indigo-700 hover:bg-indigo-100"
                          >
                            <Send className="h-3 w-3" />
                            {simulatingId === ch.id ? '进线中...' : '模拟客户进线'}
                          </button>
                          {isAdmin && (
                            <button
                              type="button"
                              onClick={async () => {
                                await deskApi.deleteChannel(token, ch.id)
                                await refreshAll()
                              }}
                              className="rounded-lg p-1.5 text-zinc-400 hover:bg-rose-50 hover:text-rose-600"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </button>
                          )}
                        </div>
                      </div>
                      <div className="mt-2 flex flex-wrap items-center gap-3 text-[11px] text-zinc-400">
                        <span className="font-mono">
                          回调地址：{apiOrigin}/api/v1/channels/{ch.id}/webhook
                        </span>
                        {ch.last_event_at && <span>最近进线：{formatTime(ch.last_event_at)}</span>}
                      </div>
                      {simResult?.channelId === ch.id && (
                        <div className="mt-2 rounded-lg bg-zinc-50 p-2.5 text-xs text-zinc-700">
                          <span className="font-medium text-indigo-700">模拟自动回复：</span>
                          {simResult.reply}
                        </div>
                      )}
                    </div>
                  ))}
                </div>
              </section>
            </>
          )}

          {/* TAB 3: External Business Tool Connectors */}
          {tab === 'tools' && settings && (
            <section className="rounded-2xl border border-zinc-200/80 bg-white p-5 shadow-2xs">
              <h2 className="text-sm font-semibold text-zinc-900">外部业务工具扩展</h2>
              <p className="mt-0.5 text-xs text-zinc-500">
                接入外部 ERP、仓储物流、会员 CRM 等标准工具服务，按需启用供智能客服实时查询
              </p>

              {isAdmin && (
                <form onSubmit={(e) => void handleAddExternalTool(e)} className="mt-4 grid gap-2 sm:grid-cols-12">
                  <input
                    value={newToolName}
                    onChange={(e) => setNewToolName(e.target.value)}
                    placeholder="服务名称（如：顺丰物流查询接口）"
                    className="rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-2 text-xs sm:col-span-3"
                  />
                  <input
                    value={newToolEndpoint}
                    onChange={(e) => setNewToolEndpoint(e.target.value)}
                    placeholder="服务地址（https://...）"
                    className="rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-2 text-xs sm:col-span-4"
                  />
                  <input
                    value={newToolDesc}
                    onChange={(e) => setNewToolDesc(e.target.value)}
                    placeholder="用途说明（选填）"
                    className="rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-2 text-xs sm:col-span-3"
                  />
                  <button
                    type="submit"
                    disabled={!newToolName.trim() || !newToolEndpoint.trim()}
                    className="inline-flex items-center justify-center gap-1 rounded-xl bg-zinc-900 px-3 py-2 text-xs font-medium text-white hover:bg-zinc-800 disabled:opacity-40 sm:col-span-2"
                  >
                    <Plus className="h-3.5 w-3.5" />
                    添加服务
                  </button>
                </form>
              )}

              <div className="mt-4 space-y-2.5">
                {(settings.mcp_servers ?? []).length === 0 ? (
                  <div className="rounded-xl border border-dashed border-zinc-200 py-8 text-center text-xs text-zinc-400">
                    当前使用系统内置电商订单与退款工具；如需扩展外部 ERP/CRM 服务，可在上方添加
                  </div>
                ) : (
                  settings.mcp_servers.map((srv) => (
                    <div
                      key={srv.id}
                      className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-zinc-200/80 p-3.5"
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-2">
                          <span className="text-xs font-semibold text-zinc-900">{srv.name}</span>
                          <span
                            className={cn(
                              'rounded-full px-2 py-0.5 text-[10px] font-medium',
                              srv.enabled ? 'bg-emerald-50 text-emerald-700' : 'bg-zinc-100 text-zinc-500',
                            )}
                          >
                            {srv.enabled ? '已启用' : '已停用'}
                          </span>
                        </div>
                        <div className="mt-0.5 truncate font-mono text-[11px] text-zinc-400">
                          {srv.endpoint}
                        </div>
                        <div className="mt-0.5 text-[11px] text-zinc-500">{srv.description}</div>
                        {toolProbeMap[srv.id] && (
                          <div
                            className={cn(
                              'mt-1.5 text-[11px]',
                              toolProbeMap[srv.id].ok ? 'text-emerald-700' : 'text-rose-700',
                            )}
                          >
                            {toolProbeMap[srv.id].message}
                          </div>
                        )}
                      </div>
                      <div className="flex items-center gap-2">
                        <button
                          type="button"
                          onClick={() => void handleTestTool(srv)}
                          className="rounded-lg border border-zinc-200 px-2.5 py-1 text-[11px] font-medium text-zinc-700 hover:bg-zinc-50"
                        >
                          检测连通性
                        </button>
                        {isAdmin && (
                          <>
                            <button
                              type="button"
                              onClick={() => {
                                const updated = settings.mcp_servers.map((x) =>
                                  x.id === srv.id ? { ...x, enabled: !x.enabled } : x,
                                )
                                void handleSaveSettings(updated)
                              }}
                              className="rounded-lg border border-zinc-200 px-2.5 py-1 text-[11px] font-medium text-zinc-700 hover:bg-zinc-50"
                            >
                              {srv.enabled ? '停用' : '启用'}
                            </button>
                            <button
                              type="button"
                              onClick={() => {
                                const updated = settings.mcp_servers.filter((x) => x.id !== srv.id)
                                void handleSaveSettings(updated)
                              }}
                              className="rounded-lg p-1.5 text-zinc-400 hover:bg-rose-50 hover:text-rose-600"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </button>
                          </>
                        )}
                      </div>
                    </div>
                  ))
                )}
              </div>
            </section>
          )}

          {/* TAB 4: Scheduled Automations */}
          {tab === 'automations' && (
            <section className="rounded-2xl border border-zinc-200/80 bg-white p-5 shadow-2xs">
              <h2 className="text-sm font-semibold text-zinc-900">客服自动化与定时巡检</h2>
              <p className="mt-0.5 text-xs text-zinc-500">
                后台按周期自动巡检超时工单、静默会话、异常包裹与服务质量，支持随时手动触发一次
              </p>

              <div className="mt-4 space-y-3">
                {automations.map((rule) => (
                  <div
                    key={rule.id}
                    className="flex flex-wrap items-start justify-between gap-4 rounded-xl border border-zinc-200/80 p-4"
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <span className="text-sm font-semibold text-zinc-900">{rule.name}</span>
                        <span className="inline-flex items-center gap-1 rounded-full bg-zinc-100 px-2.5 py-0.5 text-[11px] text-zinc-600">
                          <Clock className="h-3 w-3" />
                          {rule.schedule_label}
                        </span>
                        <span
                          className={cn(
                            'rounded-full px-2 py-0.5 text-[10px] font-medium',
                            rule.enabled ? 'bg-emerald-50 text-emerald-700' : 'bg-zinc-100 text-zinc-500',
                          )}
                        >
                          {rule.enabled ? '自动运行中' : '已关闭'}
                        </span>
                      </div>
                      {rule.last_summary ? (
                        <div className="mt-2 rounded-lg bg-zinc-50 px-3 py-2 text-xs text-zinc-700">
                          <span className="text-zinc-400">
                            上次执行（{rule.last_run_at ? formatTime(rule.last_run_at) : '刚刚'}）：
                          </span>
                          {rule.last_summary}
                        </div>
                      ) : (
                        <p className="mt-1.5 text-xs text-zinc-400">尚未执行，可点击右侧「立即执行」测试</p>
                      )}
                    </div>
                    <div className="flex shrink-0 items-center gap-2">
                      <button
                        type="button"
                        disabled={runningRuleId === rule.id}
                        onClick={() => void handleRunAutomationNow(rule)}
                        className="inline-flex items-center gap-1 rounded-xl bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-zinc-800 disabled:opacity-40"
                      >
                        <Play className="h-3 w-3" />
                        {runningRuleId === rule.id ? '执行中...' : '立即执行'}
                      </button>
                      {isAdmin && (
                        <button
                          type="button"
                          onClick={() => void handleToggleAutomation(rule)}
                          className="rounded-xl border border-zinc-200 px-3 py-1.5 text-xs font-medium text-zinc-700 hover:bg-zinc-50"
                        >
                          {rule.enabled ? '暂停' : '开启'}
                        </button>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            </section>
          )}
        </div>
      </div>
    </div>
  )
}

function channelLabel(kind: ChannelRecord['kind']): string {
  switch (kind) {
    case 'web_widget':
      return '网站挂件'
    case 'wecom':
      return '企业微信'
    case 'feishu':
      return '飞书'
    case 'wechat_mp':
      return '微信公众号'
    default:
      return '自定义渠道'
  }
}

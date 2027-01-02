import { useState } from 'react'
import { Play, Plus, Trash2 } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { cn } from '@vera/ui'
import type { APIToolGroup, APIToolTestResult, MCPServerConfig, WorkspaceSettings } from '@/lib/types'

interface SettingsToolsPanelProps {
  token: string
  isAdmin: boolean
  settings: WorkspaceSettings
  apiToolGroups: APIToolGroup[]
  onSaveSettings: (overrideServers?: MCPServerConfig[]) => Promise<void>
  onRefresh: () => Promise<void>
  onNotice: (msg: string) => void
  onError: (msg: string) => void
}

export function SettingsToolsPanel({
  token,
  isAdmin,
  settings,
  apiToolGroups,
  onSaveSettings,
  onRefresh,
  onNotice,
  onError,
}: SettingsToolsPanelProps) {
  const { t } = useI18n()

  const [newToolName, setNewToolName] = useState('')
  const [newToolEndpoint, setNewToolEndpoint] = useState('')
  const [newToolDesc, setNewToolDesc] = useState('')
  const [toolProbeMap, setToolProbeMap] = useState<Record<string, { ok: boolean; message: string }>>({})

  const [tgName, setTgName] = useState('')
  const [tgBaseURL, setTgBaseURL] = useState('')
  const [tgAuthKind, setTgAuthKind] = useState<'none' | 'bearer' | 'hmac_sha256'>('hmac_sha256')
  const [tgSecret, setTgSecret] = useState('')
  const [tgPath, setTgPath] = useState('/healthz')
  const [tgMethod, setTgMethod] = useState<'GET' | 'POST'>('GET')
  const [tgDebugResult, setTgDebugResult] = useState<Record<string, APIToolTestResult>>({})
  const [tgTestingId, setTgTestingId] = useState<string | null>(null)

  const handleAddExternalTool = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!newToolName.trim() || !newToolEndpoint.trim()) return
    const next: MCPServerConfig[] = [
      ...(settings.mcp_servers ?? []),
      {
        id: `tool-${Date.now().toString(36)}`,
        name: newToolName.trim(),
        endpoint: newToolEndpoint.trim(),
        description: newToolDesc.trim() || t('settings.mcpDefaultDesc'),
        enabled: true,
      },
    ]
    setNewToolName('')
    setNewToolEndpoint('')
    setNewToolDesc('')
    await onSaveSettings(next)
  }

  const handleTestTool = async (tool: MCPServerConfig) => {
    if (!token) return
    const res = await deskApi.testToolServer(token, tool.endpoint, tool.auth_header)
    setToolProbeMap((prev) => ({ ...prev, [tool.id]: { ok: res.ok, message: res.message } }))
  }

  const handleCreateAPIToolGroup = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!token || !tgName.trim() || !tgBaseURL.trim()) return
    try {
      await deskApi.upsertAPIToolGroup(token, {
        name: tgName.trim(),
        base_url: tgBaseURL.trim(),
        auth_kind: tgAuthKind,
        auth_header: 'Authorization',
        auth_secret: tgSecret.trim(),
        description: t('settings.apiGroupDefaultDesc'),
        tools: [
          {
            name: 'default_query',
            method: tgMethod,
            path: tgPath.trim() || '/',
            description: t('settings.apiGroupDefaultToolDesc'),
            read_only: true,
          },
        ],
      })
      setTgName('')
      setTgBaseURL('')
      setTgSecret('')
      onNotice(t('settings.apiGroupCreatedNotice'))
      await onRefresh()
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('settings.apiGroupCreateFailed'))
    }
  }

  const handleTestAPIToolGroup = async (g: APIToolGroup) => {
    if (!token) return
    setTgTestingId(g.id)
    try {
      const firstTool = g.tools[0] ?? { method: 'GET' as const, path: '/' }
      const res = await deskApi.testAPITool(token, g.id, {
        method: firstTool.method,
        path: firstTool.path,
        params: {},
      })
      setTgDebugResult((prev) => ({ ...prev, [g.id]: res }))
    } finally {
      setTgTestingId(null)
    }
  }

  return (
    <>
      <section className="py-6">
        <h2 className="text-sm font-semibold text-[var(--foreground)]">{t('settings.mcpTitle')}</h2>
        <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{t('settings.mcpDesc')}</p>

        {isAdmin && (
          <form onSubmit={(e) => void handleAddExternalTool(e)} className="mt-4 grid gap-2 sm:grid-cols-12">
            <input
              value={newToolName}
              onChange={(e) => setNewToolName(e.target.value)}
              placeholder={t('settings.mcpNamePlaceholder')}
              className="rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-2 text-xs sm:col-span-3"
            />
            <input
              value={newToolEndpoint}
              onChange={(e) => setNewToolEndpoint(e.target.value)}
              placeholder={t('settings.mcpEndpointPlaceholder')}
              className="rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-2 text-xs sm:col-span-4"
            />
            <input
              value={newToolDesc}
              onChange={(e) => setNewToolDesc(e.target.value)}
              placeholder={t('settings.mcpDescPlaceholder')}
              className="rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-2 text-xs sm:col-span-3"
            />
            <button
              type="submit"
              disabled={!newToolName.trim() || !newToolEndpoint.trim()}
              className="inline-flex items-center justify-center gap-1 rounded-xl bg-[var(--primary)] text-[var(--primary-foreground)] px-3 py-2 text-xs font-medium text-white hover:brightness-105 disabled:opacity-40 sm:col-span-2"
            >
              <Plus className="h-3.5 w-3.5" />
              {t('settings.mcpAdd')}
            </button>
          </form>
        )}

        <div className="mt-4 space-y-2.5">
          {(settings.mcp_servers ?? []).length === 0 ? (
            <div className="rounded-xl border border-dashed border-[var(--border)] py-8 text-center text-xs text-[var(--muted-foreground)]">
              {t('settings.mcpEmpty')}
            </div>
          ) : (
            settings.mcp_servers.map((srv) => (
              <div
                key={srv.id}
                className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--border)] p-3.5"
              >
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span className="text-xs font-semibold text-[var(--foreground)]">{srv.name}</span>
                    <span
                      className={cn(
                        'rounded-full px-2 py-0.5 text-[10px] font-medium',
                        srv.enabled ? 'bg-[var(--success-surface)] text-[var(--success-foreground)]' : 'bg-[var(--accent)] text-[var(--muted-foreground)]',
                      )}
                    >
                      {srv.enabled ? t('common.enabled') : t('common.disabled')}
                    </span>
                  </div>
                  <div className="mt-0.5 truncate font-mono text-[11px] text-[var(--muted-foreground)]">
                    {srv.endpoint}
                  </div>
                  <div className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">{srv.description}</div>
                  {toolProbeMap[srv.id] && (
                    <div
                      className={cn(
                        'mt-1.5 text-[11px]',
                        toolProbeMap[srv.id].ok ? 'text-[var(--success-foreground)]' : 'text-[var(--error-foreground)]',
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
                    className="rounded-lg border border-[var(--border)] px-2.5 py-1 text-[11px] font-medium text-[var(--foreground)]/85 hover:bg-[var(--secondary)]"
                  >
                    {t('settings.mcpProbe')}
                  </button>
                  {isAdmin && (
                    <>
                      <button
                        type="button"
                        onClick={() => {
                          const updated = settings.mcp_servers.map((x) =>
                            x.id === srv.id ? { ...x, enabled: !x.enabled } : x,
                          )
                          void onSaveSettings(updated)
                        }}
                        className="rounded-lg border border-[var(--border)] px-2.5 py-1 text-[11px] font-medium text-[var(--foreground)]/85 hover:bg-[var(--secondary)]"
                      >
                        {srv.enabled ? t('common.disable') : t('common.enable')}
                      </button>
                      <button
                        type="button"
                        onClick={() => {
                          const updated = settings.mcp_servers.filter((x) => x.id !== srv.id)
                          void onSaveSettings(updated)
                        }}
                        className="rounded-lg p-1.5 text-[var(--muted-foreground)] hover:bg-[var(--error-surface)] hover:text-[var(--error-foreground)]"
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

      {/* Declarative No-Code HTTP API Tool Groups + Inline Debugger */}
      <section className="py-6">
        <h2 className="text-sm font-semibold text-[var(--foreground)]">{t('settings.apiGroupTitle')}</h2>
        <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{t('settings.apiGroupDesc')}</p>

        {isAdmin && (
          <form
            onSubmit={(e) => void handleCreateAPIToolGroup(e)}
            className="mt-4 grid gap-2 rounded-xl border border-[var(--border)] bg-[var(--secondary)]/60 p-3.5 sm:grid-cols-12"
          >
            <input
              value={tgName}
              onChange={(e) => setTgName(e.target.value)}
              placeholder={t('settings.apiGroupNamePlaceholder')}
              className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs sm:col-span-4"
            />
            <input
              value={tgBaseURL}
              onChange={(e) => setTgBaseURL(e.target.value)}
              placeholder={t('settings.apiGroupBasePlaceholder')}
              className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs sm:col-span-5"
            />
            <select
              value={tgAuthKind}
              onChange={(e) =>
                setTgAuthKind(e.target.value as 'none' | 'bearer' | 'hmac_sha256')
              }
              className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs sm:col-span-3"
            >
              <option value="hmac_sha256">{t('settings.apiGroupAuthHmac')}</option>
              <option value="bearer">{t('settings.apiGroupAuthBearer')}</option>
              <option value="none">{t('settings.apiGroupAuthNone')}</option>
            </select>
            <select
              value={tgMethod}
              onChange={(e) => setTgMethod(e.target.value as 'GET' | 'POST')}
              className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs sm:col-span-2"
            >
              <option value="GET">GET</option>
              <option value="POST">POST</option>
            </select>
            <input
              value={tgPath}
              onChange={(e) => setTgPath(e.target.value)}
              placeholder={t('settings.apiGroupPathPlaceholder')}
              className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 font-mono text-xs sm:col-span-4"
            />
            <input
              type="password"
              value={tgSecret}
              onChange={(e) => setTgSecret(e.target.value)}
              placeholder={t('settings.apiGroupSecretPlaceholder')}
              className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs sm:col-span-4"
            />
            <button
              type="submit"
              disabled={!tgName.trim() || !tgBaseURL.trim()}
              className="inline-flex items-center justify-center gap-1 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] px-3 py-1.5 text-xs font-medium text-white hover:brightness-105 disabled:opacity-40 sm:col-span-2"
            >
              <Plus className="h-3.5 w-3.5" />
              {t('common.add')}
            </button>
          </form>
        )}

        <div className="mt-4 space-y-2.5">
          {apiToolGroups.length === 0 ? (
            <div className="rounded-xl border border-dashed border-[var(--border)] py-7 text-center text-xs text-[var(--muted-foreground)]">
              {t('settings.apiGroupEmpty')}
            </div>
          ) : (
            apiToolGroups.map((g) => {
              const dbg = tgDebugResult[g.id]
              return (
                <div key={g.id} className="rounded-xl border border-[var(--border)] p-3.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="text-xs font-semibold text-[var(--foreground)]">{g.name}</span>
                        <span className="rounded-md bg-[var(--accent)] px-1.5 py-0.5 font-mono text-[10px] text-[var(--muted-foreground)]">
                          {g.auth_kind === 'hmac_sha256'
                            ? 'HMAC-SHA256'
                            : g.auth_kind === 'bearer'
                              ? 'Bearer'
                              : 'No Auth'}
                        </span>
                      </div>
                      <div className="mt-0.5 truncate font-mono text-[11px] text-[var(--muted-foreground)]">
                        {g.base_url}
                        {g.tools[0] ? ` · ${g.tools[0].method} ${g.tools[0].path}` : ''}
                      </div>
                    </div>
                    <div className="flex items-center gap-1.5">
                      <button
                        type="button"
                        disabled={tgTestingId === g.id}
                        onClick={() => void handleTestAPIToolGroup(g)}
                        className="inline-flex items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1 text-[11px] font-medium text-[var(--foreground)]/85 hover:bg-[var(--secondary)]"
                      >
                        <Play className="h-3 w-3" />
                        {tgTestingId === g.id
                          ? t('settings.apiGroupDebugging')
                          : t('settings.apiGroupDebug')}
                      </button>
                      {isAdmin && (
                        <button
                          type="button"
                          onClick={async () => {
                            await deskApi.deleteAPIToolGroup(token, g.id)
                            await onRefresh()
                          }}
                          className="rounded-lg p-1.5 text-[var(--muted-foreground)] hover:bg-[var(--error-surface)] hover:text-[var(--error-foreground)]"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      )}
                    </div>
                  </div>
                  {dbg && (
                    <div className="mt-2.5 rounded-lg bg-[var(--secondary)] p-2.5 font-mono text-[11px]">
                      <div className={dbg.ok ? 'text-[var(--success-foreground)]' : 'text-[var(--error-foreground)]'}>
                        {dbg.ok ? `HTTP ${dbg.status_code}` : t('settings.apiGroupCallFailed')} ·{' '}
                        {dbg.latency_ms}ms · {dbg.request_url}
                      </div>
                      <pre className="mt-1 max-h-24 overflow-auto whitespace-pre-wrap text-[var(--muted-foreground)]">
                        {dbg.error_detail || dbg.response || t('common.emptyResponse')}
                      </pre>
                    </div>
                  )}
                </div>
              )
            })
          )}
        </div>
      </section>
    </>
  )
}

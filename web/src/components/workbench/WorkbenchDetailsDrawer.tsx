import { useState } from 'react'
import { Link } from 'react-router-dom'
import {
  AlertTriangle,
  ChevronDown,
  ChevronRight,
  Database,
  Loader2,
  X,
} from 'lucide-react'
import { useI18n } from '@/i18n'
import { formatExecutionStatus, formatToolLabel } from '@/lib/labels'
import type { RichCRMProfileResponse } from '@/lib/commerceTypes'
import type { AssistWithSummary } from '@/lib/sessionSummary'
import type {
  AssistSuggestion,
  CRMProfileResponse,
  HandoffPackage,
  ToolExecutionRecord,
  VisitorInsightsBundle,
  VisitorMemory,
} from '@/lib/types'
import { cn } from '@vera/ui'
import { WorkbenchCRMTab } from '@/components/workbench/WorkbenchCRMTab'

interface WorkbenchDetailsDrawerProps {
  token: string
  activeId: string
  inspectorOpen: boolean
  onClose: () => void
  rightTab: 'copilot' | 'crm' | 'context'
  onChangeRightTab: (tab: 'copilot' | 'crm' | 'context') => void
  ticketNotice: string | null
  assist: AssistWithSummary | null
  assistLoading: boolean
  onGenerateAssist: () => void
  onInsertReply: (reply: string) => void
  onSendReplyNow: (reply: string) => Promise<void>
  onSelectCitation?: (citation: AssistSuggestion['citations'][number]) => void
  onPrefillTicketFromSummary?: () => void
  onOpenResolveWithSummary?: () => void
  busy: boolean
  crm: CRMProfileResponse | null
  insights: VisitorInsightsBundle | null
  memories: VisitorMemory[]
  pendingMemories: VisitorMemory[]
  visitorMemoryEnabled: boolean
  onToggleVisitorMemoryEnabled: (checked: boolean) => Promise<void>
  handoffPkg: HandoffPackage | null
  toolTrace: ToolExecutionRecord[]
  onRefreshDetail: (convId: string) => Promise<void>
}

export function WorkbenchDetailsDrawer({
  token,
  activeId,
  inspectorOpen,
  onClose,
  rightTab,
  onChangeRightTab,
  ticketNotice,
  assist,
  assistLoading,
  onGenerateAssist,
  onInsertReply,
  onSendReplyNow,
  onSelectCitation,
  onPrefillTicketFromSummary,
  onOpenResolveWithSummary,
  busy,
  crm,
  insights,
  memories,
  pendingMemories,
  visitorMemoryEnabled,
  onToggleVisitorMemoryEnabled,
  handoffPkg,
  toolTrace,
  onRefreshDetail,
}: WorkbenchDetailsDrawerProps) {
  const { locale, t } = useI18n()
  const [showTrace, setShowTrace] = useState(true)

  if (!inspectorOpen) return null

  return (
    <>
      <div
        className="vera-backdrop fixed inset-0 z-30 xl:hidden"
        onClick={onClose}
      />
      <aside className="fixed inset-y-0 right-0 z-40 flex w-[min(320px,90vw)] shrink-0 min-h-0 flex-col overflow-hidden border-l border-[var(--sidebar-border)] bg-[var(--sidebar)] shadow-2xl xl:static xl:z-auto xl:w-[308px] xl:shadow-none">
        <div className="flex h-[52px] shrink-0 items-end justify-between border-b border-[var(--border)] px-5">
          <div className="flex items-end gap-5">
            {[
              { id: 'crm' as const, label: t('wb.tabCustomer') },
              { id: 'copilot' as const, label: t('wb.tabCopilot') },
              { id: 'context' as const, label: t('wb.tabActivity') },
            ].map((tabItem) => (
              <button
                key={tabItem.id}
                type="button"
                onClick={() => onChangeRightTab(tabItem.id)}
                className={cn(
                  'cursor-pointer border-b-2 pb-3 text-[12.5px] font-medium transition-colors',
                  rightTab === tabItem.id
                    ? 'border-[var(--primary)] text-[var(--foreground)]'
                    : 'border-transparent text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                )}
              >
                {tabItem.label}
              </button>
            ))}
          </div>
          <button
            type="button"
            onClick={onClose}
            className="mb-2.5 cursor-pointer rounded-lg p-1 text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] xl:hidden"
            aria-label={t('common.close')}
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {ticketNotice && (
          <div className="mx-4 mt-3 flex items-center justify-between rounded-lg border border-[var(--success)]/25 bg-[var(--success-surface)] px-3 py-2 text-xs text-[var(--success-foreground)]">
            <span>{ticketNotice}</span>
            <Link to="/desk/tickets" className="font-medium underline">
              查看
            </Link>
          </div>
        )}

        <div className="flex-1 overflow-y-auto px-5 py-4">
          {rightTab === 'copilot' && (
            <div className="space-y-4">
              <div className="flex items-center justify-between">
                <span className="text-xs font-medium text-[var(--foreground)]">{t('wb.copilotTitle')}</span>
                <button
                  type="button"
                  disabled={!activeId || assistLoading}
                  onClick={onGenerateAssist}
                  className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-lg bg-[var(--primary)] px-2.5 text-[11px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105 disabled:opacity-40"
                >
                  {assistLoading ? <Loader2 className="h-3 w-3 animate-spin" /> : null}
                  {assist ? t('wb.copilotRegenerate') : t('wb.copilotGenerate')}
                </button>
              </div>

              {assist ? (
                <div className="space-y-4 divide-y divide-[var(--border)] text-xs">
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between text-[11px] text-[var(--muted-foreground)]">
                      <span>{t('wb.copilotSummary')}</span>
                      <span>{t('wb.copilotConfidence', { level: assist.confidence })}</span>
                    </div>
                    <p className="leading-relaxed text-[var(--foreground)]">{assist.summary}</p>
                    {assist.structured_summary && (
                      <div className="mt-2 space-y-1.5 rounded-xl border border-[var(--border)] bg-[var(--card)] p-2.5 text-[11px]">
                        <div className="flex items-center justify-between gap-2">
                          <span className="font-medium text-[var(--foreground)]">
                            {t('wb.copilotStructuredTitle')}
                          </span>
                          <div className="flex items-center gap-2">
                            {onPrefillTicketFromSummary && (
                              <button
                                type="button"
                                onClick={onPrefillTicketFromSummary}
                                className="cursor-pointer font-medium text-[var(--primary)] hover:underline"
                              >
                                {t('wb.copilotToTicket')}
                              </button>
                            )}
                            {onOpenResolveWithSummary && (
                              <button
                                type="button"
                                onClick={onOpenResolveWithSummary}
                                className="cursor-pointer font-medium text-[var(--primary)] hover:underline"
                              >
                                {t('wb.copilotToResolve')}
                              </button>
                            )}
                          </div>
                        </div>
                        <div className="space-y-1 text-[var(--muted-foreground)]">
                          <div>
                            <span className="font-medium text-[var(--foreground)]/85">
                              {t('wb.copilotFieldBackground')}：
                            </span>
                            {assist.structured_summary.background}
                          </div>
                          <div>
                            <span className="font-medium text-[var(--foreground)]/85">
                              {t('wb.copilotFieldIssue')}：
                            </span>
                            {assist.structured_summary.customer_issue}
                          </div>
                          <div>
                            <span className="font-medium text-[var(--foreground)]/85">
                              {t('wb.copilotFieldProgress')}：
                            </span>
                            {assist.structured_summary.progress}
                          </div>
                          <div>
                            <span className="font-medium text-[var(--foreground)]/85">
                              {t('wb.copilotFieldResolution')}：
                            </span>
                            {assist.structured_summary.resolution}
                          </div>
                        </div>
                      </div>
                    )}
                  </div>

                  <div className="space-y-2.5 pt-4">
                    <div className="text-[11px] font-medium text-[var(--muted-foreground)]">
                      {t('wb.copilotEditableHint')}
                    </div>
                    <p className="whitespace-pre-wrap rounded-xl border border-[var(--border)] bg-[var(--card)] p-3 leading-relaxed text-[var(--foreground)]">
                      {assist.suggested_reply}
                    </p>
                    <div className="flex gap-2">
                      <button
                        type="button"
                        onClick={() => onInsertReply(assist.suggested_reply)}
                        className="h-7.5 flex-1 cursor-pointer rounded-lg border border-[var(--input)] bg-[var(--card)] text-xs font-medium text-[var(--foreground)] hover:bg-[var(--accent)]"
                      >
                        {t('wb.copilotInsert')}
                      </button>
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => void onSendReplyNow(assist.suggested_reply)}
                        className="h-7.5 flex-1 cursor-pointer rounded-lg bg-[var(--primary)] text-xs font-medium text-[var(--primary-foreground)] hover:brightness-105 disabled:opacity-40"
                      >
                        {t('wb.copilotSendNow')}
                      </button>
                    </div>
                  </div>

                  {assist.recommended_actions?.length > 0 && (
                    <div className="pt-4">
                      <div className="text-[11px] font-medium text-[var(--muted-foreground)]">
                        {t('wb.copilotActions')}
                      </div>
                      <ul className="mt-1.5 list-disc space-y-1 pl-4 text-[var(--foreground)]">
                        {assist.recommended_actions.map((act, idx) => (
                          <li key={idx}>{act}</li>
                        ))}
                      </ul>
                    </div>
                  )}

                  {assist.citations?.length > 0 && (
                    <div className="pt-4">
                      <div className="text-[11px] font-medium text-[var(--muted-foreground)]">
                        {t('wb.copilotCitations')}
                      </div>
                      <div className="mt-1.5 divide-y divide-[var(--border)]">
                        {assist.citations.map((c) => (
                          <button
                            key={c.doc_id}
                            type="button"
                            onClick={() => onSelectCitation?.(c)}
                            title={t('wb.copilotCitationInspect')}
                            className="group flex w-full cursor-pointer items-start justify-between gap-2 py-2 text-left transition-colors first:pt-0 hover:text-[var(--primary)]"
                          >
                            <div className="min-w-0 flex-1">
                              <div className="font-medium text-[var(--foreground)] group-hover:text-[var(--primary)]">
                                {c.title}
                              </div>
                              <p className="mt-0.5 line-clamp-2 text-[11px] text-[var(--muted-foreground)]">
                                {c.excerpt}
                              </p>
                            </div>
                            <ChevronRight className="mt-0.5 h-3.5 w-3.5 shrink-0 text-[var(--muted-foreground)] opacity-60 group-hover:opacity-100" />
                          </button>
                        ))}
                      </div>
                    </div>
                  )}
                </div>
              ) : (
                <p className="py-8 text-center text-xs leading-relaxed text-[var(--muted-foreground)]">
                  {t('wb.copilotEmpty')}
                </p>
              )}
            </div>
          )}

          {rightTab === 'crm' && (
            <WorkbenchCRMTab
              token={token}
              activeId={activeId}
              crm={crm as RichCRMProfileResponse | null}
              insights={insights}
              memories={memories}
              pendingMemories={pendingMemories}
              visitorMemoryEnabled={visitorMemoryEnabled}
              onToggleVisitorMemoryEnabled={onToggleVisitorMemoryEnabled}
              onRefreshDetail={onRefreshDetail}
            />
          )}

          {rightTab === 'context' && (
            <div className="divide-y divide-[var(--border)]">
              <div className="pb-4">
                <h3 className="flex items-center gap-1.5 text-xs font-medium text-[var(--foreground)]">
                  <AlertTriangle className="h-3.5 w-3.5 text-[var(--warning)]" />
                  {locale === 'en' ? 'Human Handoff Summary' : '人工交接摘要'}
                </h3>
                {handoffPkg ? (
                  <div className="mt-2.5 space-y-2 border-l-2 border-[var(--border)] pl-3 text-xs">
                    <div>
                      <div className="text-[10.5px] text-[var(--muted-foreground)]">
                        {locale === 'en' ? 'Trigger Reason' : '触发原因'}
                      </div>
                      <div className="mt-0.5 font-medium text-[var(--foreground)]">
                        {handoffPkg.reason}
                      </div>
                    </div>
                    <div>
                      <div className="text-[10.5px] text-[var(--muted-foreground)]">
                        {locale === 'en' ? 'Customer Intent' : '客户意图'}
                      </div>
                      <div className="mt-0.5 text-[var(--muted-foreground)]">
                        {handoffPkg.intent || '—'}
                      </div>
                    </div>
                    <div>
                      <div className="text-[10.5px] text-[var(--muted-foreground)]">
                        {locale === 'en' ? 'Suggested Next Step' : '建议下一步'}
                      </div>
                      <div className="mt-0.5 text-[var(--muted-foreground)]">
                        {handoffPkg.suggested_next_step}
                      </div>
                    </div>
                  </div>
                ) : (
                  <p className="mt-2 text-[11.5px] text-[var(--muted-foreground)]">
                    {locale === 'en' ? 'No human handoff triggered in this conversation' : '当前会话未触发转人工'}
                  </p>
                )}
              </div>

              <div className="pt-4">
                <button
                  type="button"
                  onClick={() => setShowTrace((v) => !v)}
                  className="flex w-full cursor-pointer items-center justify-between text-xs font-medium text-[var(--foreground)]"
                >
                  <span className="flex items-center gap-1.5">
                    <Database className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                    {locale === 'en' ? `Tool Executions (${toolTrace.length})` : `业务操作记录 (${toolTrace.length})`}
                  </span>
                  {showTrace ? (
                    <ChevronDown className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                  ) : (
                    <ChevronRight className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                  )}
                </button>
                {showTrace && (
                  <div className="mt-2.5 divide-y divide-[var(--border)]">
                    {toolTrace.length === 0 ? (
                      <p className="text-[11.5px] text-[var(--muted-foreground)]">
                        {locale === 'en' ? 'No tool executions yet' : '暂无操作记录'}
                      </p>
                    ) : (
                      toolTrace.map((trace) => (
                        <div key={trace.id} className="py-2 text-xs">
                          <div className="flex items-center justify-between">
                            <span className="font-mono text-[11px] font-medium text-[var(--foreground)]">
                              {formatToolLabel(trace.tool_name, locale)}
                            </span>
                            <span
                              className={cn(
                                'text-[10.5px] font-medium',
                                trace.status === 'succeeded' && 'text-[var(--success-foreground)]',
                                trace.status === 'uncertain' && 'text-[var(--error-foreground)]',
                                trace.status === 'failed' && 'text-[var(--muted-foreground)]',
                              )}
                            >
                              {formatExecutionStatus(trace.status, locale)}
                            </span>
                          </div>
                          {trace.error_message && (
                            <div className="mt-1 text-[11px] text-[var(--error-foreground)]">
                              {trace.error_message}
                            </div>
                          )}
                        </div>
                      ))
                    )}
                  </div>
                )}
              </div>
            </div>
          )}
        </div>
      </aside>
    </>
  )
}

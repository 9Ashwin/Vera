import { useEffect, useState } from 'react'
import { Brain, Check, History, Pencil, Plus, Trash2, X } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type { VisitorMemory } from '@/lib/types'
import { Switch } from '@vera/ui'
import { memoryCategoryLabel } from '@/components/workbench/workbenchLabels'

interface WorkbenchMemorySectionProps {
  token: string
  activeId: string
  memories: VisitorMemory[]
  pendingMemories: VisitorMemory[]
  visitorMemoryEnabled: boolean
  onToggleVisitorMemoryEnabled: (checked: boolean) => Promise<void>
  onRefreshDetail: (convId: string) => Promise<void>
}

export function WorkbenchMemorySection({
  token,
  activeId,
  memories,
  pendingMemories,
  visitorMemoryEnabled,
  onToggleVisitorMemoryEnabled,
  onRefreshDetail,
}: WorkbenchMemorySectionProps) {
  const { locale, t } = useI18n()
  const [addingMemory, setAddingMemory] = useState(false)
  const [memoryHistory, setMemoryHistory] = useState<VisitorMemory[]>([])
  const [showMemoryHistory, setShowMemoryHistory] = useState(false)
  const [editingMemId, setEditingMemId] = useState<string | null>(null)
  const [editMemCat, setEditMemCat] = useState<VisitorMemory['category']>('fact')
  const [editMemText, setEditMemText] = useState('')
  const [newMemCat, setNewMemCat] = useState<VisitorMemory['category']>('preference')
  const [newMemText, setNewMemText] = useState('')

  useEffect(() => {
    setShowMemoryHistory(false)
    setMemoryHistory([])
    setEditingMemId(null)
  }, [activeId])

  return (
    <div className="py-4">
      <div className="flex items-center justify-between gap-2">
        <h4 className="flex items-center gap-1.5 text-xs font-medium text-[var(--foreground)]">
          <Brain className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
          {t('wb.memories')} ({memories.length})
        </h4>
        <div className="flex items-center gap-2">
          <Switch
            checked={visitorMemoryEnabled}
            onCheckedChange={onToggleVisitorMemoryEnabled}
            ariaLabel={t('wb.crmMemoryToggle')}
          />
          <button
            type="button"
            onClick={() => setAddingMemory((v) => !v)}
            className="inline-flex cursor-pointer items-center gap-0.5 text-[11.5px] font-medium text-[var(--primary)] hover:underline"
          >
            <Plus className="h-3 w-3" />
            {addingMemory ? t('wb.collapse') : t('wb.add')}
          </button>
          {(memories.length > 0 || pendingMemories.length > 0) && (
            <button
              type="button"
              onClick={async () => {
                if (!activeId || !window.confirm(t('wb.crmClearMemoriesConfirm'))) return
                await deskApi.clearConversationMemories(token, activeId)
                setMemoryHistory([])
                await onRefreshDetail(activeId)
              }}
              className="cursor-pointer text-[11px] text-[var(--muted-foreground)] hover:text-[var(--error-foreground)]"
              title={t('wb.crmClearMemories')}
            >
              {t('wb.crmClearMemories')}
            </button>
          )}
        </div>
      </div>

      {!visitorMemoryEnabled && (
        <p className="mt-1.5 rounded-lg bg-[var(--secondary)] px-2.5 py-1.5 text-[11px] text-[var(--muted-foreground)]">
          {t('wb.crmMemoryPaused')}
        </p>
      )}

      {pendingMemories.length > 0 && (
        <div className="mt-2.5 space-y-1.5 rounded-lg border border-amber-200/80 bg-amber-50/60 p-2">
          <div className="text-[11px] font-medium text-amber-900">
            {t('wb.crmPendingMemories')} ({pendingMemories.length})
          </div>
          {pendingMemories.map((pm) => (
            <div key={pm.id} className="flex items-start justify-between gap-2 text-[11.5px]">
              <div className="min-w-0 leading-relaxed text-[var(--foreground)]">
                <span className="mr-1 text-[10.5px] font-medium text-amber-800">
                  [{memoryCategoryLabel(pm.category, locale)}]
                </span>
                {pm.content}
              </div>
              <div className="flex shrink-0 items-center gap-1">
                <button
                  type="button"
                  onClick={async () => {
                    await deskApi.approveVisitorMemory(token, pm.id)
                    if (activeId) await onRefreshDetail(activeId)
                  }}
                  className="cursor-pointer rounded p-0.5 text-emerald-700 hover:bg-emerald-100"
                  title={t('wb.crmApproveMemory')}
                >
                  <Check className="h-3.5 w-3.5" />
                </button>
                <button
                  type="button"
                  onClick={async () => {
                    await deskApi.rejectVisitorMemory(token, pm.id)
                    if (activeId) await onRefreshDetail(activeId)
                  }}
                  className="cursor-pointer rounded p-0.5 text-[var(--muted-foreground)] hover:bg-rose-100 hover:text-[var(--error-foreground)]"
                  title={t('wb.crmRejectMemory')}
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              </div>
            </div>
          ))}
        </div>
      )}

      <div className="mt-2 divide-y divide-[var(--border)]">
        {memories.length === 0 ? (
          <p className="text-[11.5px] text-[var(--muted-foreground)]">
            {t('wb.crmNoMemories')}
          </p>
        ) : (
          memories.map((mem) => (
            <div
              key={mem.id}
              className="group flex items-start justify-between gap-2 py-2 text-xs first:pt-1 last:pb-0"
            >
              {editingMemId === mem.id ? (
                <form
                  onSubmit={async (e) => {
                    e.preventDefault()
                    if (!editMemText.trim()) return
                    await deskApi.updateVisitorMemory(token, mem.id, {
                      category: editMemCat,
                      content: editMemText.trim(),
                      tier: mem.tier ?? 'stable',
                    })
                    setEditingMemId(null)
                    if (activeId) await onRefreshDetail(activeId)
                  }}
                  className="flex w-full gap-1.5"
                >
                  <select
                    value={editMemCat}
                    onChange={(e) => setEditMemCat(e.target.value as VisitorMemory['category'])}
                    className="rounded border border-[var(--input)] bg-[var(--card)] px-1 py-0.5 text-[11px]"
                  >
                    <option value="profile">{memoryCategoryLabel('profile', locale)}</option>
                    <option value="preference">{memoryCategoryLabel('preference', locale)}</option>
                    <option value="invoice">{memoryCategoryLabel('invoice', locale)}</option>
                    <option value="fact">{memoryCategoryLabel('fact', locale)}</option>
                    <option value="risk">{memoryCategoryLabel('risk', locale)}</option>
                  </select>
                  <input
                    value={editMemText}
                    onChange={(e) => setEditMemText(e.target.value)}
                    className="min-w-0 flex-1 rounded border border-[var(--input)] bg-[var(--card)] px-2 py-0.5 text-[11px] focus:outline-none"
                  />
                  <button
                    type="submit"
                    className="cursor-pointer rounded bg-[var(--primary)] px-2 py-0.5 text-[10.5px] text-[var(--primary-foreground)]"
                  >
                    {t('common.save')}
                  </button>
                  <button
                    type="button"
                    onClick={() => setEditingMemId(null)}
                    className="cursor-pointer rounded px-1.5 py-0.5 text-[10.5px] text-[var(--muted-foreground)] hover:bg-[var(--secondary)]"
                  >
                    {t('common.cancel')}
                  </button>
                </form>
              ) : (
                <>
                  <div className="min-w-0 leading-relaxed">
                    <span className="mr-1.5 text-[11px] font-medium text-[var(--muted-foreground)]">
                      [{memoryCategoryLabel(mem.category, locale)}]
                    </span>
                    <span className="text-[12px] text-[var(--foreground)]">
                      {mem.content}
                    </span>
                  </div>
                  <div className="flex shrink-0 items-center gap-1 opacity-0 transition-opacity group-hover:opacity-100">
                    <button
                      type="button"
                      onClick={() => {
                        setEditingMemId(mem.id)
                        setEditMemCat(mem.category)
                        setEditMemText(mem.content)
                      }}
                      className="cursor-pointer text-[var(--muted-foreground)] hover:text-[var(--foreground)]"
                      title={t('wb.crmEditMemory')}
                    >
                      <Pencil className="h-3 w-3" />
                    </button>
                    <button
                      type="button"
                      onClick={async () => {
                        await deskApi.deleteVisitorMemory(token, mem.id)
                        if (activeId) await onRefreshDetail(activeId)
                      }}
                      className="cursor-pointer text-[var(--muted-foreground)] hover:text-[var(--error-foreground)]"
                      title={t('wb.crmDeleteMemory')}
                    >
                      <Trash2 className="h-3 w-3" />
                    </button>
                  </div>
                </>
              )}
            </div>
          ))
        )}
      </div>

      {addingMemory && (
        <form
          onSubmit={async (e) => {
            e.preventDefault()
            if (!activeId || !newMemText.trim()) return
            await deskApi.addConversationMemory(token, activeId, newMemCat, newMemText.trim())
            setNewMemText('')
            setAddingMemory(false)
            await onRefreshDetail(activeId)
          }}
          className="mt-2.5 flex gap-1.5"
        >
          <select
            value={newMemCat}
            onChange={(e) => setNewMemCat(e.target.value as VisitorMemory['category'])}
            className="rounded-lg border border-[var(--input)] bg-[var(--card)] px-1.5 py-1 text-[11px] text-[var(--foreground)]"
          >
            <option value="profile">{memoryCategoryLabel('profile', locale)}</option>
            <option value="preference">{memoryCategoryLabel('preference', locale)}</option>
            <option value="invoice">{memoryCategoryLabel('invoice', locale)}</option>
            <option value="fact">{memoryCategoryLabel('fact', locale)}</option>
            <option value="risk">{memoryCategoryLabel('risk', locale)}</option>
          </select>
          <input
            value={newMemText}
            onChange={(e) => setNewMemText(e.target.value)}
            placeholder={t('wb.crmAddMemoryPlaceholder')}
            className="min-w-0 flex-1 rounded-lg border border-[var(--input)] bg-[var(--card)] px-2.5 py-1 text-[11px] text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none"
          />
          <button
            type="submit"
            disabled={!newMemText.trim()}
            className="cursor-pointer rounded-lg bg-[var(--primary)] px-2.5 py-1 text-[11px] font-medium text-[var(--primary-foreground)] disabled:opacity-40"
          >
            {t('common.save')}
          </button>
        </form>
      )}

      <div className="mt-2">
        <button
          type="button"
          onClick={async () => {
            if (!activeId) return
            const next = !showMemoryHistory
            setShowMemoryHistory(next)
            if (next) {
              const bundle = await deskApi.listConversationMemories(token, activeId, true).catch(() => null)
              setMemoryHistory(bundle?.history ?? [])
            }
          }}
          className="inline-flex cursor-pointer items-center gap-1 text-[11px] text-[var(--muted-foreground)] hover:text-[var(--foreground)]"
        >
          <History className="h-3 w-3" />
          {showMemoryHistory ? t('wb.crmHistoryHide') : t('wb.crmHistoryToggle')}
        </button>
        {showMemoryHistory && (
          <div className="mt-1.5 space-y-1 border-l-2 border-[var(--border)] pl-2.5 text-[11px] text-[var(--muted-foreground)]">
            {memoryHistory.length === 0 ? (
              <div>{t('wb.crmNoHistory')}</div>
            ) : (
              memoryHistory.map((hm) => (
                <div key={hm.id} className="leading-snug line-through opacity-75">
                  [{memoryCategoryLabel(hm.category, locale)}] {hm.content}
                </div>
              ))
            )}
          </div>
        )}
      </div>
    </div>
  )
}

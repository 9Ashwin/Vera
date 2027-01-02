import { useState } from 'react'
import { BookOpen, Pencil, RotateCcw, Trash2 } from 'lucide-react'
import { useI18n } from '@/i18n'
import { MarkdownBody } from '@/components/MarkdownMessage'
import { cn, formatTime } from '@/components/ui'
import type { KnowledgeChunk, KnowledgeDoc, KnowledgeRevision } from '@/lib/types'

interface KnowledgeDocViewerProps {
  activeDoc: KnowledgeDoc | null
  isAdmin: boolean
  viewSubTab: 'article' | 'chunks' | 'revisions'
  onChangeSubTab: (tab: 'article' | 'chunks' | 'revisions') => void
  chunks: KnowledgeChunk[]
  revisions: KnowledgeRevision[]
  onEdit: (doc: KnowledgeDoc) => void
  onDelete: (doc: KnowledgeDoc) => Promise<void>
  onSaveChunk: (chunkId: string, content: string) => Promise<void>
  onRollback: (rev: KnowledgeRevision) => Promise<void>
}

export function KnowledgeDocViewer({
  activeDoc,
  isAdmin,
  viewSubTab,
  onChangeSubTab,
  chunks,
  revisions,
  onEdit,
  onDelete,
  onSaveChunk,
  onRollback,
}: KnowledgeDocViewerProps) {
  const { t } = useI18n()
  const [editingChunkId, setEditingChunkId] = useState<string | null>(null)
  const [editingChunkText, setEditingChunkText] = useState('')

  const fileTypeLabel = (ft?: string): string => {
    switch (ft) {
      case 'pdf':
        return 'PDF'
      case 'docx':
        return 'Word'
      case 'xlsx':
        return 'Excel'
      case 'csv':
        return 'CSV'
      case 'text':
        return t('knowledge.fileText')
      default:
        return t('knowledge.fileDoc')
    }
  }

  if (!activeDoc) {
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-2 text-xs text-[var(--muted-foreground)]">
        <BookOpen className="h-8 w-8 opacity-40" />
        <span>{t('knowledge.selectPrompt')}</span>
      </div>
    )
  }

  return (
    <div className="flex-1 overflow-y-auto bg-[var(--card)]">
      <div className="mx-auto max-w-[740px] px-10 py-8">
        <div className="flex items-start justify-between gap-4">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2 text-[11px] text-[var(--muted-foreground)]">
              {activeDoc.doc_kind === 'rule' && (
                <span className="rounded bg-[var(--warning-surface)] px-1.5 py-0.5 text-[10px] font-semibold text-[var(--warning-foreground)]">
                  {t('knowledge.kindRule')}
                </span>
              )}
              {activeDoc.doc_kind === 'faq' && (
                <span className="rounded bg-[var(--primary)] px-1.5 py-0.5 text-[10px] font-medium text-white">
                  FAQ
                </span>
              )}
              <span className="rounded bg-[var(--accent)] px-1.5 py-0.5 font-mono text-[10px] font-semibold text-[var(--foreground)] tabular-nums">
                v{activeDoc.version_no ?? 1}
              </span>
              {activeDoc.owner_name && (
                <>
                  <span>{t('knowledge.ownerBadge', { owner: activeDoc.owner_name })}</span>
                  <span>·</span>
                </>
              )}
              <span>{activeDoc.category || t('knowledge.catGeneral')}</span>
              <span>·</span>
              <span>{fileTypeLabel(activeDoc.file_type)}</span>
              {(activeDoc.hit_count ?? 0) > 0 && (
                <>
                  <span>·</span>
                  <span>{t('knowledge.hitsCount', { count: activeDoc.hit_count ?? 0 })}</span>
                </>
              )}
              {activeDoc.expires_at && (
                <>
                  <span>·</span>
                  <span>{t('knowledge.expiresOn', { date: activeDoc.expires_at.slice(0, 10) })}</span>
                </>
              )}
              <span>·</span>
              <span>{formatTime(activeDoc.updated_at)}</span>
            </div>
            {(activeDoc.applicable_scope || (activeDoc.entity_aliases?.length ?? 0) > 0 || (activeDoc.linked_tools?.length ?? 0) > 0) && (
              <div className="mt-2 flex flex-wrap items-center gap-1.5 text-[11px] text-[var(--muted-foreground)]">
                {activeDoc.applicable_scope && (
                  <span className="rounded-md border border-[var(--border)] bg-[var(--secondary)] px-2 py-0.5">
                    {t('knowledge.scopeBadge', { scope: activeDoc.applicable_scope })}
                  </span>
                )}
                {(activeDoc.entity_aliases ?? []).map((alias) => (
                  <span key={alias} className="rounded-md bg-[var(--accent)] px-2 py-0.5">
                    {alias}
                  </span>
                ))}
                {(activeDoc.linked_tools ?? []).map((toolName) => (
                  <span
                    key={toolName}
                    className="rounded-md border border-[var(--primary)]/25 bg-[var(--primary)]/8 px-1.5 py-0.5 font-mono text-[10px] text-[var(--primary)]"
                  >
                    {toolName}
                  </span>
                ))}
              </div>
            )}
            {activeDoc.doc_kind === 'faq' && (activeDoc.similar_questions?.length ?? 0) > 0 && (
              <div className="mt-2 flex flex-wrap gap-1.5">
                {activeDoc.similar_questions?.map((sq) => (
                  <span
                    key={sq}
                    className="rounded-md bg-[var(--accent)] px-2 py-0.5 text-[11px] text-[var(--muted-foreground)]"
                  >
                    {sq}
                  </span>
                ))}
              </div>
            )}
            <h2 className="mt-1.5 text-2xl font-semibold tracking-tight text-[var(--foreground)]">
              {activeDoc.title}
            </h2>
          </div>

          {isAdmin && (
            <div className="flex shrink-0 items-center gap-1 pt-1">
              <button
                type="button"
                onClick={() => onEdit(activeDoc)}
                className="inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-xs font-medium text-[var(--muted-foreground)] transition hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
              >
                <Pencil className="h-3.5 w-3.5" />
                {t('knowledge.edit')}
              </button>
              <button
                type="button"
                onClick={() => void onDelete(activeDoc)}
                title={t('knowledge.delete')}
                className="inline-flex items-center gap-1 rounded-lg p-1.5 text-[var(--muted-foreground)] transition hover:bg-[var(--error-surface)] hover:text-[var(--error-foreground)]"
              >
                <Trash2 className="h-3.5 w-3.5" />
              </button>
            </div>
          )}
        </div>

        {/* Quiet Underline Sub-Tabs */}
        <div className="mt-5 flex items-center gap-5 border-b border-[var(--border)]">
          {[
            { id: 'article' as const, label: t('knowledge.subTabArticle') },
            { id: 'chunks' as const, label: t('knowledge.subTabChunks', { count: chunks.length }) },
            { id: 'revisions' as const, label: t('knowledge.subTabRevisions', { count: revisions.length }) },
          ].map((st) => (
            <button
              key={st.id}
              type="button"
              onClick={() => onChangeSubTab(st.id)}
              className={cn(
                'border-b-2 pb-2.5 text-xs font-medium transition-colors',
                viewSubTab === st.id
                  ? 'border-[var(--primary)] text-[var(--foreground)]'
                  : 'border-transparent text-[var(--muted-foreground)] hover:text-[var(--foreground)]/85',
              )}
            >
              {st.label}
            </button>
          ))}
        </div>

        <div className="pt-6">
          {viewSubTab === 'article' && (
            <div className="text-[14px] leading-7 text-[var(--foreground)]">
              <MarkdownBody content={activeDoc.content} />
            </div>
          )}

          {viewSubTab === 'chunks' && (
            <div className="divide-y divide-[var(--border)]">
              {chunks.length === 0 ? (
                <div className="py-12 text-center text-xs text-[var(--muted-foreground)]">{t('knowledge.noChunks')}</div>
              ) : (
                chunks.map((c) => {
                  const isEditing = editingChunkId === c.id
                  return (
                    <div key={c.id} className="py-5 first:pt-0">
                      <div className="flex items-center justify-between">
                        <span className="text-[11px] font-medium text-[var(--muted-foreground)]">
                          #{c.chunk_index + 1} · {c.content.length} chars
                        </span>
                        {isAdmin && !isEditing && (
                          <button
                            type="button"
                            onClick={() => {
                              setEditingChunkId(c.id)
                              setEditingChunkText(c.content)
                            }}
                            className="text-xs font-medium text-[var(--muted-foreground)] hover:text-[var(--foreground)]"
                          >
                            {t('knowledge.edit')}
                          </button>
                        )}
                      </div>
                      {isEditing ? (
                        <div className="mt-2.5 space-y-2">
                          <textarea
                            rows={5}
                            value={editingChunkText}
                            onChange={(e) => setEditingChunkText(e.target.value)}
                            className="w-full rounded-xl border border-[var(--input)] p-3 font-mono text-xs focus:border-zinc-500 focus:outline-none"
                          />
                          <div className="flex justify-end gap-2">
                            <button
                              type="button"
                              onClick={() => setEditingChunkId(null)}
                              className="rounded-lg px-3 py-1 text-xs text-[var(--muted-foreground)] hover:bg-[var(--accent)]"
                            >
                              {t('knowledge.cancel')}
                            </button>
                            <button
                              type="button"
                              onClick={async () => {
                                if (!editingChunkText.trim()) return
                                await onSaveChunk(c.id, editingChunkText)
                                setEditingChunkId(null)
                              }}
                              className="rounded-lg bg-[var(--primary)] px-3 py-1 text-xs font-medium text-white"
                            >
                              {t('common.save')}
                            </button>
                          </div>
                        </div>
                      ) : (
                        <div className="mt-2 text-sm text-[var(--foreground)]/85">
                          <MarkdownBody content={c.content} />
                        </div>
                      )}
                    </div>
                  )
                })
              )}
            </div>
          )}

          {viewSubTab === 'revisions' && (
            <div className="divide-y divide-[var(--border)]">
              {revisions.length === 0 ? (
                <div className="py-12 text-center text-xs text-[var(--muted-foreground)]">{t('knowledge.noRevisions')}</div>
              ) : (
                revisions.map((rev) => (
                  <div key={rev.id} className="py-4 first:pt-0">
                    <div className="flex items-center justify-between">
                      <div className="flex items-center gap-2 text-xs">
                        <span className="font-medium text-[var(--foreground)]">{rev.title}</span>
                        <span className="text-[var(--muted-foreground)]">{formatTime(rev.created_at)}</span>
                      </div>
                      {isAdmin && (
                        <button
                          type="button"
                          onClick={() => void onRollback(rev)}
                          className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-[11px] font-medium text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                        >
                          <RotateCcw className="h-3 w-3" />
                          {t('knowledge.rollbackBtn')}
                        </button>
                      )}
                    </div>
                    <p className="mt-1.5 line-clamp-2 whitespace-pre-wrap text-xs text-[var(--muted-foreground)]">
                      {rev.content}
                    </p>
                  </div>
                ))
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}

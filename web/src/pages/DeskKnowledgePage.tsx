import { useCallback, useEffect, useRef, useState } from 'react'
import { FilePlus2, FlaskConical, Globe, Search, Upload } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useDeskContext } from '@/lib/deskContext'
import { useI18n } from '@/i18n'
import { WorkspaceSkillsPanel } from '@/components/WorkspaceSkillsPanel'
import { KnowledgeDocEditor, KnowledgeImportURLModal } from '@/components/knowledge/KnowledgeDocEditor'
import { KnowledgeDocViewer } from '@/components/knowledge/KnowledgeDocViewer'
import { KnowledgeLabPanel } from '@/components/knowledge/KnowledgeLabPanel'
import { KnowledgeMiningPanel } from '@/components/knowledge/KnowledgeMiningPanel'
import { KnowledgeSearchPanel } from '@/components/knowledge/KnowledgeSearchPanel'
import { formatTagList, normalizeDocKind, parseTagList, type KnowledgeDocKind } from '@/lib/knowledgeGovernance'
import { OPS_TOOLS_ENABLED } from '@/lib/opsTools'
import type {
  KnowledgeChunk,
  KnowledgeDoc,
  KnowledgeMiningItem,
  KnowledgeRevision,
  WorkspaceSkill,
} from '@/lib/types'
import { cn, formatTime } from '@/components/ui'

export function DeskKnowledgePage() {
  const { token, operator } = useDeskContext()
  const { t } = useI18n()
  const isAdmin = operator?.role === 'admin' || operator?.role === 'owner'

  const categoryOptions = [
    { id: '__all__', label: t('knowledge.catAll') },
    { id: 'returns', label: t('knowledge.catReturns') },
    { id: 'shipping', label: t('knowledge.catShipping') },
    { id: 'claims', label: t('knowledge.catClaims') },
    { id: 'invoice', label: t('knowledge.catInvoice') },
    { id: 'general', label: t('knowledge.catGeneral') },
  ]

  const [tab, setTab] = useState<'docs' | 'mining' | 'search' | 'skills'>('docs')
  const [docs, setDocs] = useState<KnowledgeDoc[]>([])
  const [miningItems, setMiningItems] = useState<KnowledgeMiningItem[]>([])
  const [urlModalOpen, setUrlModalOpen] = useState(false)
  const [labOpen, setLabOpen] = useState(false)
  const [workspaceSkills, setWorkspaceSkills] = useState<WorkspaceSkill[]>([])
  const [activeCategory, setActiveCategory] = useState('__all__')
  const [activeDocKind, setActiveDocKind] = useState<'all' | KnowledgeDocKind>('all')
  const [docFilter, setDocFilter] = useState('')
  const [activeDocId, setActiveDocId] = useState<string>('')
  const [editorMode, setEditorMode] = useState<'view' | 'edit' | 'create'>('view')
  const [viewSubTab, setViewSubTab] = useState<'article' | 'chunks' | 'revisions'>('article')

  // Editor fields
  const [editTitle, setEditTitle] = useState('')
  const [editSlug, setEditSlug] = useState('')
  const [editCategory, setEditCategory] = useState('')
  const [editDocKind, setEditDocKind] = useState<KnowledgeDocKind>('document')
  const [editSimilarQuestions, setEditSimilarQuestions] = useState('')
  const [editExpiresAt, setEditExpiresAt] = useState('')
  const [editEntityAliases, setEditEntityAliases] = useState('')
  const [editApplicableScope, setEditApplicableScope] = useState('')
  const [editLinkedTools, setEditLinkedTools] = useState('')
  const [editOwnerName, setEditOwnerName] = useState('')
  const [editContent, setEditContent] = useState('')
  const [saving, setSaving] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [notice, setNotice] = useState<string | null>(null)
  const [errorMsg, setErrorMsg] = useState<string | null>(null)

  // Chunks & Revisions
  const [chunks, setChunks] = useState<KnowledgeChunk[]>([])
  const [revisions, setRevisions] = useState<KnowledgeRevision[]>([])

  const fileInputRef = useRef<HTMLInputElement>(null)

  const refresh = useCallback(async () => {
    if (!token) return
    const [d, ws, m] = await Promise.all([
      deskApi.listKnowledge(token),
      deskApi.listWorkspaceSkills(token).catch(() => [] as WorkspaceSkill[]),
      deskApi.listKnowledgeMining(token).catch(() => [] as KnowledgeMiningItem[]),
    ])
    setDocs(d)
    setWorkspaceSkills(ws)
    setMiningItems(m)
    setActiveDocId((cur) => {
      if (cur && d.some((doc) => doc.id === cur)) return cur
      return d[0]?.id ?? ''
    })
  }, [token])

  useEffect(() => {
    void refresh()
  }, [refresh])

  const activeDoc = docs.find((d) => d.id === activeDocId) ?? null

  const loadDocExtras = useCallback(async () => {
    if (!token || !activeDocId) {
      setChunks([])
      setRevisions([])
      return
    }
    const [cList, rList] = await Promise.all([
      deskApi.listKnowledgeChunks(token, activeDocId).catch(() => []),
      deskApi.listKnowledgeRevisions(token, activeDocId).catch(() => []),
    ])
    setChunks(cList)
    setRevisions(rList)
  }, [token, activeDocId])

  useEffect(() => {
    void loadDocExtras()
  }, [loadDocExtras])

  // Dynamically derive unique categories from loaded docs plus defaults
  const uniqueDocCategories = Array.from(
    new Set(docs.map((d) => d.category || t('knowledge.catGeneral'))),
  )

  const startCreate = () => {
    setTab('docs')
    setEditorMode('create')
    setEditTitle('')
    setEditSlug('')
    setEditCategory(activeCategory !== '__all__' ? activeCategory : t('knowledge.catGeneral'))
    setEditDocKind('document')
    setEditSimilarQuestions('')
    setEditExpiresAt('')
    setEditEntityAliases('')
    setEditApplicableScope('')
    setEditLinkedTools('')
    setEditOwnerName(operator?.name || '')
    setEditContent('')
    setErrorMsg(null)
  }

  const startEdit = (doc: KnowledgeDoc) => {
    setTab('docs')
    setActiveDocId(doc.id)
    setEditorMode('edit')
    setEditTitle(doc.title)
    setEditSlug(doc.slug)
    setEditCategory(doc.category || t('knowledge.catGeneral'))
    setEditDocKind(normalizeDocKind(doc.doc_kind))
    setEditSimilarQuestions((doc.similar_questions || []).join('\n'))
    setEditExpiresAt(doc.expires_at ? doc.expires_at.slice(0, 10) : '')
    setEditEntityAliases(formatTagList(doc.entity_aliases))
    setEditApplicableScope(doc.applicable_scope ?? '')
    setEditLinkedTools(formatTagList(doc.linked_tools))
    setEditOwnerName(doc.owner_name ?? '')
    setEditContent(doc.content)
    setErrorMsg(null)
  }

  const handleMultiFormatUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file || !token) return
    setUploading(true)
    setErrorMsg(null)
    try {
      const cat = activeCategory !== '__all__' ? activeCategory : t('knowledge.catGeneral')
      const saved = await deskApi.uploadKnowledgeFile(token, file, cat)
      await refresh()
      setTab('docs')
      setActiveDocId(saved.id)
      setEditorMode('view')
      setViewSubTab('article')
      setNotice(t('knowledge.uploadedNotice', { title: saved.title }))
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : t('knowledge.uploadFailed'))
    } finally {
      setUploading(false)
      e.target.value = ''
    }
  }

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!editTitle.trim() || !editContent.trim() || saving) return
    setSaving(true)
    setErrorMsg(null)
    try {
      const similar = editSimilarQuestions
        .split('\n')
        .map((s) => s.trim())
        .filter(Boolean)
      const saved = await deskApi.upsertKnowledge(
        token,
        editTitle.trim(),
        editSlug.trim(),
        editContent,
        editCategory || t('knowledge.catGeneral'),
        {
          doc_kind: editDocKind,
          similar_questions: editDocKind === 'faq' ? similar : [],
          expires_at: editExpiresAt.trim() || undefined,
          entity_aliases: parseTagList(editEntityAliases),
          applicable_scope: editApplicableScope.trim(),
          linked_tools: parseTagList(editLinkedTools),
          owner_name: editOwnerName.trim(),
        },
      )
      await refresh()
      setActiveDocId(saved.id)
      setEditorMode('view')
      await loadDocExtras()
      setNotice(t('knowledge.savedNotice', { title: saved.title }))
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : t('knowledge.saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  const handleSaveChunk = async (chunkId: string, content: string) => {
    if (!token || !content.trim()) return
    await deskApi.updateKnowledgeChunk(token, chunkId, content)
    await loadDocExtras()
    setNotice(t('knowledge.chunkSaved'))
  }

  const handleRollback = async (rev: KnowledgeRevision) => {
    if (!token || !activeDoc) return
    if (!window.confirm(t('knowledge.rollbackConfirm', { title: activeDoc.title, time: formatTime(rev.created_at) })))
      return
    await deskApi.rollbackKnowledgeRevision(token, activeDoc.id, rev.id)
    await refresh()
    await loadDocExtras()
    setViewSubTab('article')
    setNotice(t('knowledge.rollbackDone'))
  }

  const handleDelete = async (doc: KnowledgeDoc) => {
    if (!window.confirm(t('knowledge.deleteConfirm', { title: doc.title }))) return
    setErrorMsg(null)
    try {
      await deskApi.deleteKnowledge(token, doc.id)
      setEditorMode('view')
      setActiveDocId('')
      await refresh()
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : t('knowledge.saveFailed'))
    }
  }

  const filteredDocs = docs.filter((d) => {
    if (activeCategory !== '__all__' && (d.category || t('knowledge.catGeneral')) !== activeCategory) return false
    if (activeDocKind !== 'all' && normalizeDocKind(d.doc_kind) !== activeDocKind) return false
    const q = docFilter.trim().toLowerCase()
    if (!q) return true
    return (
      d.title.toLowerCase().includes(q) ||
      d.content.toLowerCase().includes(q) ||
      (d.category || '').toLowerCase().includes(q) ||
      (d.applicable_scope || '').toLowerCase().includes(q) ||
      (d.owner_name || '').toLowerCase().includes(q) ||
      (d.entity_aliases ?? []).some((a) => a.toLowerCase().includes(q))
    )
  })

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-[var(--background)]">
      {/* Calm Single-Row Header */}
      <header className="flex min-h-14 shrink-0 flex-wrap items-center justify-between gap-3 border-b border-[rgba(16,27,30,0.09)] bg-[var(--card)] px-4 sm:px-6">
        <div className="flex items-center gap-5 overflow-x-auto">
          <h1 className="shrink-0 text-[15px] font-semibold tracking-tight text-[#101B1E]">
            {t('knowledge.title')}
          </h1>
          <div className="flex items-center gap-5 self-stretch">
            {[
              { id: 'docs' as const, label: t('knowledge.tabDocs', { count: docs.length }) },
              { id: 'skills' as const, label: t('knowledge.tabSkills', { count: workspaceSkills.length }) },
            ].map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => setTab(item.id)}
                className={cn(
                  'relative shrink-0 cursor-pointer py-4 text-[13px] font-medium transition-colors',
                  tab === item.id
                    ? 'text-[var(--foreground)] after:absolute after:inset-x-0 after:bottom-0 after:h-[2px] after:bg-[var(--primary)]'
                    : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                )}
              >
                {item.label}
              </button>
            ))}
            <span className="h-4 w-px shrink-0 bg-[var(--border)]" aria-hidden="true" />
            {[
              {
                id: 'mining' as const,
                label: t('knowledge.tabMining', {
                  count: miningItems.filter((x) => x.status === 'pending').length,
                }),
              },
              { id: 'search' as const, label: t('knowledge.tabSearch') },
            ].map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => setTab(item.id)}
                className={cn(
                  'relative shrink-0 cursor-pointer py-4 text-[13px] font-medium transition-colors',
                  tab === item.id
                    ? 'text-[var(--foreground)] after:absolute after:inset-x-0 after:bottom-0 after:h-[2px] after:bg-[var(--primary)]'
                    : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                )}
              >
                {item.label}
              </button>
            ))}
          </div>
        </div>

        <div className="flex items-center gap-2 py-1 sm:py-0">
          {OPS_TOOLS_ENABLED && (
            <button
              type="button"
              onClick={() => setLabOpen(true)}
              className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-[13px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
            >
              <FlaskConical className="h-3.5 w-3.5" />
              {t('knowledge.lab.entry')}
            </button>
          )}
          {isAdmin && (
            <>
              <input
                ref={fileInputRef}
                type="file"
                accept=".md,.markdown,.txt,.pdf,.docx,.xlsx,.csv"
                onChange={(e) => void handleMultiFormatUpload(e)}
                className="hidden"
              />
              <button
                type="button"
                disabled={uploading}
                onClick={() => fileInputRef.current?.click()}
                className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-[13px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] disabled:opacity-50"
              >
                <Upload className="h-3.5 w-3.5" />
                {uploading ? t('knowledge.importing') : t('knowledge.importDoc')}
              </button>
              <button
                type="button"
                onClick={() => {
                  setErrorMsg(null)
                  setUrlModalOpen(true)
                }}
                className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-[13px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
              >
                <Globe className="h-3.5 w-3.5" />
                {t('knowledge.importUrl')}
              </button>
              <button
                type="button"
                onClick={startCreate}
                className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[#0F172A] px-3 py-1.5 text-[13px] font-medium text-white shadow-2xs transition-colors hover:brightness-105"
              >
                <FilePlus2 className="h-3.5 w-3.5" />
                {t('knowledge.newDoc')}
              </button>
            </>
          )}
        </div>
      </header>

      {(notice || errorMsg) && (
        <div
          className={cn(
            'flex items-center justify-between border-b px-6 py-2 text-[13px]',
            errorMsg
              ? 'border-rose-200 bg-[var(--error-surface)] text-[var(--error-foreground)]'
              : 'border-[var(--primary)]/25 bg-[var(--primary)]/10 text-[var(--foreground)]',
          )}
        >
          <span>{errorMsg || notice}</span>
          <button
            type="button"
            onClick={() => {
              setNotice(null)
              setErrorMsg(null)
            }}
            className="text-[var(--muted-foreground)] hover:text-[var(--foreground)]"
          >
            {t('common.close')}
          </button>
        </div>
      )}

      {/* TAB 1: Documents Library */}
      {tab === 'docs' && (
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden md:flex-row">
          <aside className="flex max-h-56 w-full shrink-0 min-h-0 flex-col border-b border-[var(--border)] bg-[var(--sidebar)] md:max-h-none md:w-[284px] md:border-r md:border-b-0">
            <div className="space-y-2 px-3.5 pt-3.5 pb-2.5">
              <div className="relative">
                <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                <input
                  value={docFilter}
                  onChange={(e) => setDocFilter(e.target.value)}
                  placeholder={t('knowledge.searchDocsPlaceholder')}
                  className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] py-1.5 pl-8 pr-2.5 text-xs text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none"
                />
              </div>
              <select
                value={activeCategory}
                onChange={(e) => setActiveCategory(e.target.value)}
                aria-label={t('knowledge.categoryLabel')}
                className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs text-[var(--foreground)]/85 focus:border-[var(--ring)] focus:outline-none"
              >
                <option value="__all__">
                  {t('knowledge.catAll')} ({docs.length})
                </option>
                {uniqueDocCategories.map((cat) => (
                  <option key={cat} value={cat}>
                    {cat}
                  </option>
                ))}
              </select>
              <div className="flex flex-wrap gap-1">
                {(['all', 'rule', 'document', 'faq'] as const).map((dk) => (
                  <button
                    key={dk}
                    type="button"
                    onClick={() => setActiveDocKind(dk)}
                    className={cn(
                      'cursor-pointer rounded-md px-2 py-0.5 text-[11px] font-medium transition-colors',
                      activeDocKind === dk
                        ? 'bg-[var(--foreground)] text-[var(--card)]'
                        : 'bg-[var(--card)] text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                    )}
                  >
                    {dk === 'all'
                      ? t('common.all')
                      : dk === 'rule'
                        ? t('knowledge.badgeRule')
                        : dk === 'faq'
                          ? 'FAQ'
                          : t('knowledge.badgeDoc')}
                  </button>
                ))}
              </div>
            </div>

            <div className="flex-1 space-y-0.5 overflow-y-auto px-2 pb-4">
              {filteredDocs.length === 0 ? (
                <div className="py-10 text-center text-xs text-[var(--muted-foreground)]">{t('knowledge.noDocs')}</div>
              ) : (
                filteredDocs.map((d) => {
                  const selected = editorMode !== 'create' && activeDocId === d.id
                  const dk = normalizeDocKind(d.doc_kind)
                  return (
                    <button
                      key={d.id}
                      type="button"
                      onClick={() => {
                        setActiveDocId(d.id)
                        setEditorMode('view')
                        setViewSubTab('article')
                      }}
                      className={cn(
                        'w-full cursor-pointer rounded-xl px-3 py-2.5 text-left transition-colors',
                        selected
                          ? 'bg-[var(--sidebar-row-selected)] shadow-2xs ring-1 ring-[var(--border)]'
                          : 'hover:bg-[var(--sidebar-row-hover)]',
                      )}
                    >
                      <div className="flex items-center justify-between gap-1.5">
                        <span
                          className={cn(
                            'line-clamp-1 text-[13px]',
                            selected ? 'font-semibold text-[var(--foreground)]' : 'font-medium text-[var(--foreground)]',
                          )}
                        >
                          {d.title}
                        </span>
                        {dk === 'rule' && (
                          <span className="shrink-0 rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-amber-700">
                            {t('knowledge.badgeRule')}
                          </span>
                        )}
                        {dk === 'faq' && (
                          <span className="shrink-0 rounded bg-[var(--primary)]/15 px-1.5 py-0.5 text-[10px] font-semibold text-[var(--primary)]">
                            FAQ
                          </span>
                        )}
                      </div>
                      <div className="mt-1 flex items-center justify-between text-[11px] text-[var(--muted-foreground)]">
                        <span>{d.category || t('knowledge.catGeneral')}</span>
                        <span className="tabular-nums">v{d.version_no ?? 1} · {d.content.length} chars</span>
                      </div>
                    </button>
                  )
                })
              )}
            </div>
          </aside>

          {/* Right Open Editorial Canvas */}
          <section className="flex min-w-0 flex-1 flex-col overflow-hidden bg-[var(--card)]">
            {editorMode === 'create' || editorMode === 'edit' ? (
              <KnowledgeDocEditor
                editorMode={editorMode}
                activeDoc={activeDoc}
                categoryOptions={categoryOptions}
                saving={saving}
                editTitle={editTitle}
                onChangeTitle={setEditTitle}
                editCategory={editCategory}
                onChangeCategory={setEditCategory}
                editSlug={editSlug}
                onChangeSlug={setEditSlug}
                editDocKind={editDocKind}
                onChangeDocKind={setEditDocKind}
                editExpiresAt={editExpiresAt}
                onChangeExpiresAt={setEditExpiresAt}
                editSimilarQuestions={editSimilarQuestions}
                onChangeSimilarQuestions={setEditSimilarQuestions}
                editEntityAliases={editEntityAliases}
                onChangeEntityAliases={setEditEntityAliases}
                editApplicableScope={editApplicableScope}
                onChangeApplicableScope={setEditApplicableScope}
                editOwnerName={editOwnerName}
                onChangeOwnerName={setEditOwnerName}
                editLinkedTools={editLinkedTools}
                onChangeLinkedTools={setEditLinkedTools}
                editContent={editContent}
                onChangeContent={setEditContent}
                onCancel={() => setEditorMode('view')}
                onSubmit={handleSave}
              />
            ) : (
              <KnowledgeDocViewer
                activeDoc={activeDoc}
                isAdmin={isAdmin}
                viewSubTab={viewSubTab}
                onChangeSubTab={setViewSubTab}
                chunks={chunks}
                revisions={revisions}
                onEdit={startEdit}
                onDelete={handleDelete}
                onSaveChunk={handleSaveChunk}
                onRollback={handleRollback}
              />
            )}
          </section>
        </div>
      )}

      {/* TAB 2: Knowledge Retrieval Test */}
      {tab === 'search' && (
        <KnowledgeSearchPanel
          token={token}
          onOpenDoc={(docId) => {
            setActiveDocId(docId)
            setEditorMode('view')
            setViewSubTab('article')
            setTab('docs')
          }}
        />
      )}

      {/* TAB 1.5: Knowledge Mining Loop */}
      {tab === 'mining' && (
        <KnowledgeMiningPanel
          token={token}
          items={miningItems}
          onRefresh={refresh}
          onNotice={setNotice}
          onError={setErrorMsg}
        />
      )}

      {/* TAB 3: Editable Workspace SOP Playbooks */}
      {tab === 'skills' && (
        <WorkspaceSkillsPanel
          token={token}
          isAdmin={isAdmin}
          skills={workspaceSkills}
          onChanged={refresh}
          onNotice={setNotice}
        />
      )}

      {OPS_TOOLS_ENABLED && (
        <KnowledgeLabPanel token={token} open={labOpen} onClose={() => setLabOpen(false)} />
      )}

      <KnowledgeImportURLModal
        token={token}
        open={urlModalOpen}
        onClose={() => setUrlModalOpen(false)}
        onError={setErrorMsg}
        onImported={async (doc) => {
          setNotice(t('knowledge.importUrlDone'))
          await refresh()
          if (doc?.id) {
            setActiveDocId(doc.id)
            setEditorMode('view')
          }
        }}
      />
    </div>
  )
}

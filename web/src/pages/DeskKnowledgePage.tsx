import { useCallback, useEffect, useRef, useState } from 'react'
import { useOutletContext } from 'react-router-dom'
import {
  BookOpen,
  Eye,
  FilePlus2,
  FileText,
  Globe,
  History,
  Layers,
  Pencil,
  RotateCcw,
  Save,
  Search,
  Trash2,
  Upload,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { ModalDialog } from '@vera/ui'
import { WorkspaceSkillsPanel } from '@/components/WorkspaceSkillsPanel'
import type {
  KnowledgeChunk,
  KnowledgeDoc,
  KnowledgeMiningItem,
  KnowledgeRevision,
  KnowledgeSearchHit,
  Principal,
  WorkspaceSkill,
} from '@/lib/types'
import { MarkdownBody } from '@/components/MarkdownMessage'
import { cn, formatTime } from '@/components/ui'

export function DeskKnowledgePage() {
  const { token, operator } = useOutletContext<{ token: string; operator: Principal | null }>()
  const { locale, t } = useI18n()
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
  const [adoptingId, setAdoptingId] = useState<string | null>(null)
  const [adoptAnswer, setAdoptAnswer] = useState('')
  const [urlModalOpen, setUrlModalOpen] = useState(false)
  const [importUrl, setImportUrl] = useState('')
  const [importUrlTitle, setImportUrlTitle] = useState('')
  const [importUrlCat, setImportUrlCat] = useState('')
  const [importingUrl, setImportingUrl] = useState(false)
  const [workspaceSkills, setWorkspaceSkills] = useState<WorkspaceSkill[]>([])
  const [activeCategory, setActiveCategory] = useState('__all__')
  const [docFilter, setDocFilter] = useState('')
  const [activeDocId, setActiveDocId] = useState<string>('')
  const [editorMode, setEditorMode] = useState<'view' | 'edit' | 'create'>('view')
  const [viewSubTab, setViewSubTab] = useState<'article' | 'chunks' | 'revisions'>('article')
  const [splitPreview, setSplitPreview] = useState(true)

  // Editor fields
  const [editTitle, setEditTitle] = useState('')
  const [editSlug, setEditSlug] = useState('')
  const [editCategory, setEditCategory] = useState('')
  const [editDocKind, setEditDocKind] = useState<'document' | 'faq'>('document')
  const [editSimilarQuestions, setEditSimilarQuestions] = useState('')
  const [editExpiresAt, setEditExpiresAt] = useState('')
  const [editContent, setEditContent] = useState('')
  const [saving, setSaving] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [notice, setNotice] = useState<string | null>(null)
  const [errorMsg, setErrorMsg] = useState<string | null>(null)

  // Chunks & Revisions
  const [chunks, setChunks] = useState<KnowledgeChunk[]>([])
  const [editingChunkId, setEditingChunkId] = useState<string | null>(null)
  const [editingChunkText, setEditingChunkText] = useState('')
  const [revisions, setRevisions] = useState<KnowledgeRevision[]>([])

  // Hybrid retrieval test state
  const [query, setQuery] = useState('')
  const [hits, setHits] = useState<KnowledgeSearchHit[]>([])
  const [searching, setSearching] = useState(false)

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
    setEditDocKind(doc.doc_kind === 'faq' ? 'faq' : 'document')
    setEditSimilarQuestions((doc.similar_questions || []).join('\n'))
    setEditExpiresAt(doc.expires_at ? doc.expires_at.slice(0, 10) : '')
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

  const handleSaveChunk = async (chunkId: string) => {
    if (!token || !editingChunkText.trim()) return
    await deskApi.updateKnowledgeChunk(token, chunkId, editingChunkText)
    setEditingChunkId(null)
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

  const handleSearch = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!query.trim()) return
    setSearching(true)
    try {
      const res = await deskApi.searchKnowledge(token, query.trim())
      setHits(res)
    } finally {
      setSearching(false)
    }
  }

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

  const matchTypeLabel = (mt?: KnowledgeSearchHit['match_type']): string => {
    switch (mt) {
      case 'hybrid':
        return t('knowledge.matchHybrid')
      case 'semantic':
        return t('knowledge.matchSemantic')
      default:
        return t('knowledge.matchKeyword')
    }
  }

  const sampleQueries =
    locale === 'en'
      ? [
          'How does 7-day no-reason return shipping work?',
          'My parcel arrived damaged with a missing accessory',
          'How do I request a corporate VAT invoice?',
          'Are opened earbuds eligible for returns?',
        ]
      : [
          '退货运费险怎么赔付',
          '包裹摔碎少配件了怎么理赔',
          '公司报销怎么开增值税专票',
          '蓝牙耳机拆封了可以退货吗',
        ]

  const filteredDocs = docs.filter((d) => {
    if (activeCategory !== '__all__' && (d.category || t('knowledge.catGeneral')) !== activeCategory) return false
    const q = docFilter.trim().toLowerCase()
    if (!q) return true
    return (
      d.title.toLowerCase().includes(q) ||
      d.content.toLowerCase().includes(q) ||
      (d.category || '').toLowerCase().includes(q)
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
              {
                id: 'mining' as const,
                label: t('knowledge.tabMining', {
                  count: miningItems.filter((x) => x.status === 'pending').length,
                }),
              },
              { id: 'search' as const, label: t('knowledge.tabSearch') },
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
          </div>
        </div>

        {isAdmin && (
          <div className="flex items-center gap-2 py-1 sm:py-0">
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
          </div>
        )}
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
            </div>

            <div className="flex-1 space-y-0.5 overflow-y-auto px-2 pb-4">
              {filteredDocs.length === 0 ? (
                <div className="py-10 text-center text-xs text-[var(--muted-foreground)]">{t('knowledge.noDocs')}</div>
              ) : (
                filteredDocs.map((d) => {
                  const selected = editorMode !== 'create' && activeDocId === d.id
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
                      <div
                        className={cn(
                          'line-clamp-1 text-[13px]',
                          selected ? 'font-semibold text-[var(--foreground)]' : 'font-medium text-[var(--foreground)]',
                        )}
                      >
                        {d.title}
                      </div>
                      <div className="mt-1 flex items-center justify-between text-[11px] text-[var(--muted-foreground)]">
                        <span>{d.category || t('knowledge.catGeneral')}</span>
                        <span className="tabular-nums">{d.content.length} chars</span>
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
              <form onSubmit={(e) => void handleSave(e)} className="flex min-h-0 flex-1 flex-col">
                <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--border)] bg-[var(--card)] px-5 py-3">
                  <div className="flex items-center gap-2 text-xs font-semibold text-[var(--foreground)]">
                    <Pencil className="h-3.5 w-3.5 text-[var(--primary)]" />
                    {editorMode === 'create' ? t('knowledge.newDoc') : `${t('knowledge.edit')}: ${activeDoc?.title ?? ''}`}
                  </div>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={() => setSplitPreview((v) => !v)}
                      className={cn(
                        'inline-flex cursor-pointer items-center gap-1 rounded-lg border px-2.5 py-1 text-xs font-medium transition-colors',
                        splitPreview
                          ? 'border-[var(--primary)]/25 bg-[var(--primary)]/10 text-[var(--primary)]'
                          : 'border-[var(--border)] bg-[var(--card)] text-[var(--muted-foreground)] hover:bg-[var(--secondary)]',
                      )}
                    >
                      <Eye className="h-3.5 w-3.5" />
                      {t('knowledge.splitPreview')}
                    </button>
                    <button
                      type="button"
                      onClick={() => setEditorMode('view')}
                      className="cursor-pointer rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1 text-xs font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--secondary)]"
                    >
                      {t('knowledge.cancel')}
                    </button>
                    <button
                      type="submit"
                      disabled={saving || !editTitle.trim() || !editContent.trim()}
                      className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[#0F172A] px-3.5 py-1 text-xs font-medium text-white transition-colors hover:brightness-105 disabled:opacity-40"
                    >
                      <Save className="h-3.5 w-3.5" />
                      {saving ? t('knowledge.saving') : t('knowledge.saveDoc')}
                    </button>
                  </div>
                </div>

                <div className="grid grid-cols-12 gap-3 border-b border-[var(--border)] bg-[var(--card)] px-5 py-3">
                  <div className="col-span-6">
                    <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
                      {t('knowledge.titleLabel')}
                    </label>
                    <input
                      required
                      value={editTitle}
                      onChange={(e) => setEditTitle(e.target.value)}
                      className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-1.5 text-sm text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
                    />
                  </div>
                  <div className="col-span-3">
                    <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
                      {t('knowledge.categoryLabel')}
                    </label>
                    <select
                      value={editCategory}
                      onChange={(e) => setEditCategory(e.target.value)}
                      className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
                    >
                      {categoryOptions
                        .filter((c) => c.id !== '__all__')
                        .map((c) => (
                          <option key={c.id} value={c.label}>
                            {c.label}
                          </option>
                        ))}
                    </select>
                  </div>
                  <div className="col-span-3">
                    <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
                      {t('knowledge.slugLabel')}
                    </label>
                    <input
                      value={editSlug}
                      readOnly={editorMode === 'edit'}
                      onChange={(e) => setEditSlug(e.target.value)}
                      className={cn(
                        'w-full rounded-xl border border-[var(--border)] px-3 py-1.5 font-mono text-xs focus:border-[var(--ring)] focus:outline-none',
                        editorMode === 'edit' ? 'bg-[var(--accent)] text-[var(--muted-foreground)]' : 'bg-[var(--secondary)] text-[var(--foreground)] focus:bg-[var(--card)]',
                      )}
                    />
                  </div>
                  <div className="col-span-3">
                    <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
                      {t('knowledge.docKindLabel')}
                    </label>
                    <select
                      value={editDocKind}
                      onChange={(e) => setEditDocKind(e.target.value === 'faq' ? 'faq' : 'document')}
                      className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
                    >
                      <option value="document">{t('knowledge.kindDocument')}</option>
                      <option value="faq">{t('knowledge.kindFaq')}</option>
                    </select>
                  </div>
                  <div className="col-span-3">
                    <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
                      {t('knowledge.expiresAtLabel')}
                    </label>
                    <input
                      type="date"
                      value={editExpiresAt}
                      onChange={(e) => setEditExpiresAt(e.target.value)}
                      className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
                    />
                  </div>
                  {editDocKind === 'faq' && (
                    <div className="col-span-6">
                      <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
                        {t('knowledge.similarQuestionsLabel')}
                      </label>
                      <textarea
                        rows={2}
                        value={editSimilarQuestions}
                        onChange={(e) => setEditSimilarQuestions(e.target.value)}
                        placeholder={t('knowledge.similarQuestionsPlaceholder')}
                        className="w-full resize-none rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
                      />
                    </div>
                  )}
                </div>

                <div
                  className={cn(
                    'grid min-h-0 flex-1 overflow-hidden',
                    splitPreview ? 'grid-cols-2 divide-x divide-[var(--border)]/80' : 'grid-cols-1',
                  )}
                >
                  <textarea
                    required
                    value={editContent}
                    onChange={(e) => setEditContent(e.target.value)}
                    placeholder="# Policy Title"
                    className="h-full w-full resize-none bg-[var(--card)] p-5 font-mono text-xs leading-relaxed text-[var(--foreground)] focus:outline-none"
                  />
                  {splitPreview && (
                    <div className="h-full overflow-y-auto bg-[#F8F8FA] p-5">
                      <div className="mb-2 text-[11px] font-medium text-[var(--muted-foreground)]">{t('knowledge.splitPreview')}</div>
                      <div className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5 shadow-2xs">
                        {editContent.trim() ? (
                          <MarkdownBody content={editContent} />
                        ) : (
                          <p className="text-xs text-[var(--muted-foreground)]">{t('knowledge.contentLabel')}</p>
                        )}
                      </div>
                    </div>
                  )}
                </div>
              </form>
            ) : activeDoc ? (
              <div className="flex-1 overflow-y-auto bg-[var(--card)]">
                <div className="mx-auto max-w-[740px] px-10 py-8">
                  <div className="flex items-start justify-between gap-4">
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-2 text-[11px] text-[var(--muted-foreground)]">
                        {activeDoc.doc_kind === 'faq' && (
                          <span className="rounded bg-[var(--primary)] text-[var(--primary-foreground)] px-1.5 py-0.5 text-[10px] font-medium text-white">
                            FAQ
                          </span>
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
                          onClick={() => startEdit(activeDoc)}
                          className="inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-xs font-medium text-[var(--muted-foreground)] transition hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                        >
                          <Pencil className="h-3.5 w-3.5" />
                          {t('knowledge.edit')}
                        </button>
                        <button
                          type="button"
                          onClick={() => void handleDelete(activeDoc)}
                          title={t('knowledge.delete')}
                          className="inline-flex items-center gap-1 rounded-lg p-1.5 text-[var(--muted-foreground)] transition hover:bg-rose-50 hover:text-[var(--error-foreground)]"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    )}
                  </div>

                  {/* Quiet Underline Sub-Tabs */}
                  <div className="mt-5 flex items-center gap-5 border-b border-[var(--border)]">
                    {[
                      { id: 'article' as const, label: t('knowledge.subTabArticle'), icon: FileText },
                      { id: 'chunks' as const, label: t('knowledge.subTabChunks', { count: chunks.length }), icon: Layers },
                      { id: 'revisions' as const, label: t('knowledge.subTabRevisions', { count: revisions.length }), icon: History },
                    ].map((st) => (
                      <button
                        key={st.id}
                        type="button"
                        onClick={() => setViewSubTab(st.id)}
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
                                        onClick={() => void handleSaveChunk(c.id)}
                                        className="rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] px-3 py-1 text-xs font-medium text-white"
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
                                    onClick={() => void handleRollback(rev)}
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
            ) : (
              <div className="flex flex-1 flex-col items-center justify-center gap-2 text-xs text-[var(--muted-foreground)]">
                <BookOpen className="h-8 w-8 opacity-40" />
                <span>{t('knowledge.selectPrompt')}</span>
              </div>
            )}
          </section>
        </div>
      )}

      {/* TAB 2: Knowledge Retrieval Test */}
      {tab === 'search' && (
        <div className="flex-1 overflow-y-auto p-6">
          <div className="mx-auto max-w-4xl space-y-4">
            <div className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5 shadow-2xs">
              <div className="mb-3">
                <h2 className="text-sm font-semibold text-[var(--foreground)]">{t('knowledge.searchTitle')}</h2>
                <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{t('knowledge.searchDesc')}</p>
              </div>
              <form onSubmit={(e) => void handleSearch(e)} className="flex gap-2">
                <div className="relative flex-1">
                  <Search className="pointer-events-none absolute left-3.5 top-2.5 h-4 w-4 text-[var(--muted-foreground)]" />
                  <input
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                    placeholder={t('knowledge.searchInputPlaceholder')}
                    className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] py-2 pl-10 pr-3 text-sm text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
                  />
                </div>
                <button
                  type="submit"
                  disabled={searching}
                  className="cursor-pointer rounded-xl bg-[#0F172A] px-5 py-2 text-[13px] font-medium text-white shadow-2xs transition-colors hover:brightness-105 disabled:opacity-50"
                >
                  {searching ? t('knowledge.searching') : t('knowledge.searchBtn')}
                </button>
              </form>

              <div className="mt-3 flex flex-wrap gap-1.5">
                {sampleQueries.map((sample) => (
                  <button
                    key={sample}
                    type="button"
                    onClick={async () => {
                      setQuery(sample)
                      setSearching(true)
                      try {
                        setHits(await deskApi.searchKnowledge(token, sample))
                      } finally {
                        setSearching(false)
                      }
                    }}
                    className="cursor-pointer rounded-lg bg-[var(--accent)] px-3 py-1 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--primary)]/10 hover:underline"
                  >
                    {sample}
                  </button>
                ))}
              </div>
            </div>

            {hits.length === 0 ? (
              <div className="rounded-2xl border border-dashed border-[var(--border)] bg-[var(--card)] py-12 text-center text-[13px] text-[var(--muted-foreground)]">
                {t('knowledge.searchEmpty')}
              </div>
            ) : (
              <div className="space-y-3">
                {hits.map((h, idx) => (
                  <div key={h.chunk_id} className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5">
                    <div className="flex flex-wrap items-center justify-between gap-3">
                      <div className="flex items-center gap-2">
                        <span className="flex h-5 w-5 items-center justify-center rounded-full bg-[var(--primary)]/10 font-mono text-[11px] font-semibold text-[var(--primary)] tabular-nums">
                          {idx + 1}
                        </span>
                        <span className="text-sm font-semibold text-[var(--foreground)]">{h.title}</span>
                        <span className="rounded-md bg-[var(--accent)] px-2 py-0.5 text-[11px] text-[var(--muted-foreground)]">
                          {matchTypeLabel(h.match_type)}
                        </span>
                      </div>
                      <div className="flex items-center gap-3">
                        <span className="rounded-md bg-[var(--primary)]/10 px-2.5 py-0.5 text-xs font-medium text-[var(--primary)] tabular-nums">
                          {t('wb.citationRelevance', { score: h.score.toFixed(2) })}
                        </span>
                        <button
                          type="button"
                          onClick={() => {
                            setActiveDocId(h.doc_id)
                            setEditorMode('view')
                            setViewSubTab('article')
                            setTab('docs')
                          }}
                          className="cursor-pointer text-xs font-medium text-[var(--primary)] hover:underline hover:underline"
                        >
                          {t('knowledge.subTabArticle')} →
                        </button>
                      </div>
                    </div>
                    <div className="mt-3 rounded-xl bg-[var(--secondary)] p-3.5 text-xs leading-relaxed text-[var(--foreground)]/85">
                      <MarkdownBody content={h.content} />
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      )}

      {/* TAB 1.5: Knowledge Mining Loop */}
      {tab === 'mining' && (
        <div className="flex-1 overflow-y-auto p-6">
          <div className="mx-auto max-w-4xl space-y-4">
            <div className="flex items-center justify-between border-b border-[var(--border)] pb-4">
              <div>
                <h2 className="text-sm font-semibold text-[var(--foreground)]">{t('knowledge.miningTitle')}</h2>
                <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{t('knowledge.miningDesc')}</p>
              </div>
              <span className="text-xs text-[var(--muted-foreground)] tabular-nums">
                {t('knowledge.miningPendingCount', {
                  count: miningItems.filter((i) => i.status === 'pending').length,
                })}
              </span>
            </div>

            {miningItems.length === 0 ? (
              <div className="rounded-2xl border border-dashed border-[var(--border)] py-14 text-center text-xs text-[var(--muted-foreground)]">
                {t('knowledge.miningEmpty')}
              </div>
            ) : (
              <div className="divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)] bg-[var(--card)]">
                {miningItems.map((item) => {
                  const isEditing = adoptingId === item.id
                  return (
                    <div key={item.id} className="p-4">
                      <div className="flex flex-wrap items-start justify-between gap-3">
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-2">
                            <span
                              className={cn(
                                'h-1.5 w-1.5 rounded-full',
                                item.status === 'pending'
                                  ? 'bg-amber-500'
                                  : item.status === 'adopted'
                                    ? 'bg-emerald-500'
                                    : 'bg-zinc-300',
                              )}
                            />
                            <span className="text-xs font-semibold text-[var(--foreground)]">{item.question}</span>
                            <span className="rounded-md bg-[var(--accent)] px-1.5 py-0.5 text-[10px] text-[var(--muted-foreground)]">
                              {item.source_kind === 'thumbs_down'
                                ? t('knowledge.miningSourceDown')
                                : item.source_kind === 'handoff_gap'
                                  ? t('knowledge.miningSourceGap')
                                  : t('knowledge.miningSourceDeflect')}
                            </span>
                          </div>
                          {item.sample_reply && (
                            <p className="mt-1 line-clamp-2 text-[11px] text-[var(--muted-foreground)]">
                              {t('knowledge.miningContext', { reply: item.sample_reply })}
                            </p>
                          )}
                        </div>
                        {item.status === 'pending' ? (
                          <div className="flex items-center gap-1.5">
                            <button
                              type="button"
                              onClick={() => {
                                setAdoptingId(isEditing ? null : item.id)
                                setAdoptAnswer(`# ${item.question}\n\n## Verified Policy Response\n`)
                              }}
                              className="rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] px-2.5 py-1 text-[11px] font-medium text-white hover:brightness-105"
                            >
                              {isEditing ? t('knowledge.miningCollapse') : t('knowledge.miningAdopt')}
                            </button>
                            <button
                              type="button"
                              onClick={async () => {
                                await deskApi.ignoreMiningItem(token, item.id)
                                await refresh()
                              }}
                              className="rounded-lg px-2 py-1 text-[11px] text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]/85"
                            >
                              {t('knowledge.miningIgnore')}
                            </button>
                          </div>
                        ) : (
                          <span className="text-[11px] text-[var(--muted-foreground)]">
                            {item.status === 'adopted'
                              ? t('knowledge.miningAdopted')
                              : t('knowledge.miningIgnored')}
                          </span>
                        )}
                      </div>

                      {isEditing && (
                        <div className="mt-3 space-y-2 rounded-xl bg-[var(--secondary)] p-3">
                          <textarea
                            rows={4}
                            value={adoptAnswer}
                            onChange={(e) => setAdoptAnswer(e.target.value)}
                            className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] p-2.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
                          />
                          <div className="flex justify-end gap-2">
                            <button
                              type="button"
                              onClick={() => setAdoptingId(null)}
                              className="rounded-lg px-2.5 py-1 text-xs text-[var(--muted-foreground)] hover:bg-[var(--accent)]"
                            >
                              {t('knowledge.cancel')}
                            </button>
                            <button
                              type="button"
                              disabled={!adoptAnswer.trim()}
                              onClick={async () => {
                                await deskApi.adoptMiningItem(token, item.id, {
                                  title: `FAQ: ${item.question.slice(0, 28)}`,
                                  category: t('knowledge.catGeneral'),
                                  content: adoptAnswer.trim(),
                                })
                                setAdoptingId(null)
                                setNotice(t('knowledge.miningAdoptedNotice'))
                                await refresh()
                              }}
                              className="rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] px-3 py-1 text-xs font-medium text-white hover:brightness-105 disabled:opacity-40"
                            >
                              {t('knowledge.miningPublish')}
                            </button>
                          </div>
                        </div>
                      )}
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        </div>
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

      <ModalDialog
        open={urlModalOpen}
        onClose={() => !importingUrl && setUrlModalOpen(false)}
        title={t('knowledge.importUrlTitle')}
      >
        <div className="space-y-3">
          <div>
            <input
              type="url"
              value={importUrl}
              onChange={(e) => setImportUrl(e.target.value)}
              placeholder={t('knowledge.importUrlPlaceholder')}
              className="w-full rounded-lg border border-[var(--border)] px-3 py-2 text-xs text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none"
            />
            <p className="mt-1 text-[11px] text-[var(--muted-foreground)]">{t('knowledge.importUrlHint')}</p>
          </div>
          <input
            type="text"
            value={importUrlTitle}
            onChange={(e) => setImportUrlTitle(e.target.value)}
            placeholder={t('knowledge.importUrlTitlePlaceholder')}
            className="w-full rounded-lg border border-[var(--border)] px-3 py-2 text-xs text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none"
          />
          <input
            type="text"
            value={importUrlCat}
            onChange={(e) => setImportUrlCat(e.target.value)}
            placeholder={t('knowledge.importUrlCategoryPlaceholder')}
            className="w-full rounded-lg border border-[var(--border)] px-3 py-2 text-xs text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none"
          />
          <div className="flex justify-end gap-2 pt-1">
            <button
              type="button"
              disabled={importingUrl}
              onClick={() => setUrlModalOpen(false)}
              className="rounded-lg border border-[var(--border)] px-3 py-1.5 text-xs font-medium text-[var(--muted-foreground)] hover:bg-[var(--secondary)]"
            >
              {t('knowledge.cancel')}
            </button>
            <button
              type="button"
              disabled={importingUrl || !importUrl.trim()}
              onClick={async () => {
                setImportingUrl(true)
                setErrorMsg(null)
                try {
                  const doc = await deskApi.importKnowledgeURL(token, {
                    url: importUrl.trim(),
                    title: importUrlTitle.trim() || undefined,
                    category: importUrlCat.trim() || undefined,
                  })
                  setUrlModalOpen(false)
                  setImportUrl('')
                  setImportUrlTitle('')
                  setImportUrlCat('')
                  setNotice(t('knowledge.importUrlDone'))
                  await refresh()
                  if (doc?.id) {
                    setActiveDocId(doc.id)
                    setEditorMode('view')
                  }
                } catch (err: unknown) {
                  setErrorMsg(err instanceof Error ? err.message : t('knowledge.saveFailed'))
                } finally {
                  setImportingUrl(false)
                }
              }}
              className="rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] px-3.5 py-1.5 text-xs font-medium text-white hover:brightness-105 disabled:opacity-40"
            >
              {importingUrl ? t('knowledge.importUrlFetching') : t('knowledge.importUrlSubmit')}
            </button>
          </div>
        </div>
      </ModalDialog>
    </div>
  )
}

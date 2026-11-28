import { useCallback, useEffect, useRef, useState } from 'react'
import { useOutletContext } from 'react-router-dom'
import {
  BookOpen,
  Eye,
  FilePlus2,
  FileText,
  History,
  Layers,
  Pencil,
  RotateCcw,
  Save,
  Search,
  Sparkles,
  Trash2,
  Upload,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type {
  KnowledgeChunk,
  KnowledgeDoc,
  KnowledgeMiningItem,
  KnowledgeRevision,
  KnowledgeSearchHit,
  Principal,
  SkillSummary,
} from '@/lib/types'
import { MarkdownBody } from '@/components/MarkdownMessage'
import { cn, formatTime } from '@/components/ui'

const CATEGORIES = ['全部', '退换货政策', '物流与运费', '理赔与补发', '发票与票据', '通用政策']

export function DeskKnowledgePage() {
  const { token, operator } = useOutletContext<{ token: string; operator: Principal | null }>()
  const { t } = useI18n()
  const isAdmin = operator?.role === 'admin'

  const [tab, setTab] = useState<'docs' | 'mining' | 'search' | 'skills'>('docs')
  const [docs, setDocs] = useState<KnowledgeDoc[]>([])
  const [miningItems, setMiningItems] = useState<KnowledgeMiningItem[]>([])
  const [adoptingId, setAdoptingId] = useState<string | null>(null)
  const [adoptAnswer, setAdoptAnswer] = useState('')
  const [skills, setSkills] = useState<SkillSummary[]>([])
  const [activeCategory, setActiveCategory] = useState('全部')
  const [docFilter, setDocFilter] = useState('')
  const [activeDocId, setActiveDocId] = useState<string>('')
  const [editorMode, setEditorMode] = useState<'view' | 'edit' | 'create'>('view')
  const [viewSubTab, setViewSubTab] = useState<'article' | 'chunks' | 'revisions'>('article')
  const [splitPreview, setSplitPreview] = useState(true)

  // Editor fields
  const [editTitle, setEditTitle] = useState('')
  const [editSlug, setEditSlug] = useState('')
  const [editCategory, setEditCategory] = useState('通用政策')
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
    const [d, s, m] = await Promise.all([
      deskApi.listKnowledge(token),
      deskApi.listSkills(token),
      deskApi.listKnowledgeMining(token).catch(() => [] as KnowledgeMiningItem[]),
    ])
    setDocs(d)
    setSkills(s)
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

  const startCreate = () => {
    setTab('docs')
    setEditorMode('create')
    setEditTitle('')
    setEditSlug('')
    setEditCategory(activeCategory !== '全部' ? activeCategory : '通用政策')
    setEditContent('')
    setErrorMsg(null)
  }

  const startEdit = (doc: KnowledgeDoc) => {
    setTab('docs')
    setActiveDocId(doc.id)
    setEditorMode('edit')
    setEditTitle(doc.title)
    setEditSlug(doc.slug)
    setEditCategory(doc.category || '通用政策')
    setEditContent(doc.content)
    setErrorMsg(null)
  }

  const handleMultiFormatUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file || !token) return
    setUploading(true)
    setErrorMsg(null)
    try {
      const cat = activeCategory !== '全部' ? activeCategory : '通用政策'
      const saved = await deskApi.uploadKnowledgeFile(token, file, cat)
      await refresh()
      setTab('docs')
      setActiveDocId(saved.id)
      setEditorMode('view')
      setViewSubTab('article')
      setNotice(`已自动解析并导入「${saved.title}」（支持 PDF/Word/Excel/CSV/Markdown）`)
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : '导入解析失败')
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
      const saved = await deskApi.upsertKnowledge(
        token,
        editTitle.trim(),
        editSlug.trim(),
        editContent,
        editCategory,
      )
      await refresh()
      setActiveDocId(saved.id)
      setEditorMode('view')
      await loadDocExtras()
      setNotice(`文档「${saved.title}」已保存并同步生效`)
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : '保存失败')
    } finally {
      setSaving(false)
    }
  }

  const handleSaveChunk = async (chunkId: string) => {
    if (!token || !editingChunkText.trim()) return
    await deskApi.updateKnowledgeChunk(token, chunkId, editingChunkText)
    setEditingChunkId(null)
    await loadDocExtras()
    setNotice('该检索段落已更新并重新生效')
  }

  const handleRollback = async (rev: KnowledgeRevision) => {
    if (!token || !activeDoc) return
    if (!window.confirm(`确定将文档「${activeDoc.title}」恢复到 ${formatTime(rev.created_at)} 的历史版本吗？`)) return
    await deskApi.rollbackKnowledgeRevision(token, activeDoc.id, rev.id)
    await refresh()
    await loadDocExtras()
    setViewSubTab('article')
    setNotice('已回滚至选定历史版本')
  }

  const handleDelete = async (doc: KnowledgeDoc) => {
    if (!window.confirm(`确定删除政策文档「${doc.title}」吗？删除后客服将不再引用该文档。`)) return
    setErrorMsg(null)
    try {
      await deskApi.deleteKnowledge(token, doc.id)
      setEditorMode('view')
      setNotice(`已删除文档「${doc.title}」`)
      setActiveDocId('')
      await refresh()
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : '删除失败')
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

  const filteredDocs = docs.filter((d) => {
    if (activeCategory !== '全部' && (d.category || '通用政策') !== activeCategory) return false
    const q = docFilter.trim().toLowerCase()
    if (!q) return true
    return (
      d.title.toLowerCase().includes(q) ||
      d.content.toLowerCase().includes(q) ||
      (d.category || '').toLowerCase().includes(q)
    )
  })

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-white">
      {/* Calm Single-Row Header */}
      <header className="flex h-14 shrink-0 items-center justify-between border-b border-zinc-200/70 bg-white px-6">
        <div className="flex items-center gap-6">
          <h1 className="text-sm font-semibold tracking-tight text-zinc-900">{t('knowledge.title')}</h1>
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
              { id: 'skills' as const, label: t('knowledge.tabSkills', { count: skills.length }) },
            ].map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => setTab(item.id)}
                className={cn(
                  'relative py-4 text-xs font-medium transition-colors',
                  tab === item.id
                    ? 'text-zinc-950 after:absolute after:inset-x-0 after:bottom-0 after:h-[2px] after:bg-zinc-900'
                    : 'text-zinc-500 hover:text-zinc-900',
                )}
              >
                {item.label}
              </button>
            ))}
          </div>
        </div>

        {isAdmin && (
          <div className="flex items-center gap-2">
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
              className="inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-xs font-medium text-zinc-600 transition-colors hover:bg-zinc-100 hover:text-zinc-900 disabled:opacity-50"
            >
              <Upload className="h-3.5 w-3.5" />
              {uploading ? '导入中...' : '导入文件'}
            </button>
            <button
              type="button"
              onClick={startCreate}
              className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white transition-colors hover:bg-zinc-800"
            >
              <FilePlus2 className="h-3.5 w-3.5" />
              新建文档
            </button>
          </div>
        )}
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

      {/* TAB 1: Documents Library */}
      {tab === 'docs' && (
        <div className="flex min-h-0 flex-1 overflow-hidden">
          {/* Calm Left Document Rail */}
          <aside className="flex w-[284px] shrink-0 min-h-0 flex-col border-r border-zinc-200/70 bg-[#FAFAFA]">
            <div className="space-y-2 px-3.5 pt-3.5 pb-2.5">
              <div className="relative">
                <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-zinc-400" />
                <input
                  value={docFilter}
                  onChange={(e) => setDocFilter(e.target.value)}
                  placeholder="搜索文档..."
                  className="w-full rounded-lg border border-zinc-200/80 bg-white py-1.5 pl-8 pr-2.5 text-xs text-zinc-800 placeholder:text-zinc-400 focus:border-zinc-400 focus:outline-none"
                />
              </div>
              <select
                value={activeCategory}
                onChange={(e) => setActiveCategory(e.target.value)}
                aria-label="文档分类筛选"
                className="w-full rounded-lg border border-zinc-200/80 bg-white px-2.5 py-1.5 text-xs text-zinc-700 focus:border-zinc-400 focus:outline-none"
              >
                {CATEGORIES.map((cat) => (
                  <option key={cat} value={cat}>
                    {cat === '全部' ? `全部分类 (${docs.length})` : cat}
                  </option>
                ))}
              </select>
            </div>

            <div className="flex-1 space-y-0.5 overflow-y-auto px-2 pb-4">
              {filteredDocs.length === 0 ? (
                <div className="py-10 text-center text-xs text-zinc-400">暂无匹配文档</div>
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
                        'w-full rounded-xl px-3 py-2.5 text-left transition-all',
                        selected
                          ? 'bg-white shadow-2xs ring-1 ring-zinc-200/80'
                          : 'hover:bg-zinc-200/40',
                      )}
                    >
                      <div className="line-clamp-1 text-[13px] font-medium text-zinc-900">
                        {d.title}
                      </div>
                      <div className="mt-1 flex items-center justify-between text-[11px] text-zinc-400">
                        <span>{d.category || '通用政策'}</span>
                        <span className="tabular-nums">{d.content.length} 字</span>
                      </div>
                    </button>
                  )
                })
              )}
            </div>
          </aside>

          {/* Right Open Editorial Canvas */}
          <section className="flex min-w-0 flex-1 flex-col overflow-hidden bg-white">
            {editorMode === 'create' || editorMode === 'edit' ? (
              <form onSubmit={(e) => void handleSave(e)} className="flex min-h-0 flex-1 flex-col">
                <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-200/80 bg-white px-5 py-3">
                  <div className="flex items-center gap-2 text-xs font-semibold text-zinc-900">
                    <Pencil className="h-3.5 w-3.5 text-indigo-600" />
                    {editorMode === 'create' ? '新建政策文档' : `编辑文档：${activeDoc?.title ?? ''}`}
                  </div>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={() => setSplitPreview((v) => !v)}
                      className={cn(
                        'inline-flex items-center gap-1 rounded-lg border px-2.5 py-1 text-xs font-medium',
                        splitPreview
                          ? 'border-indigo-200 bg-indigo-50 text-indigo-700'
                          : 'border-zinc-200 bg-white text-zinc-600 hover:bg-zinc-50',
                      )}
                    >
                      <Eye className="h-3.5 w-3.5" />
                      {splitPreview ? '分屏预览中' : '开启预览'}
                    </button>
                    <button
                      type="button"
                      onClick={() => setEditorMode('view')}
                      className="rounded-lg border border-zinc-200 bg-white px-3 py-1 text-xs font-medium text-zinc-600 hover:bg-zinc-50"
                    >
                      取消
                    </button>
                    <button
                      type="submit"
                      disabled={saving || !editTitle.trim() || !editContent.trim()}
                      className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-900 px-3.5 py-1 text-xs font-medium text-white hover:bg-zinc-800 disabled:opacity-40"
                    >
                      <Save className="h-3.5 w-3.5" />
                      {saving ? '保存中...' : '保存文档'}
                    </button>
                  </div>
                </div>

                <div className="grid grid-cols-12 gap-3 border-b border-zinc-200/80 bg-white px-5 py-3">
                  <div className="col-span-6">
                    <label className="mb-1 block text-[11px] font-medium text-zinc-500">文档标题</label>
                    <input
                      required
                      value={editTitle}
                      onChange={(e) => setEditTitle(e.target.value)}
                      placeholder="例如：保价服务与价保赔付规则"
                      className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-1.5 text-sm text-zinc-900 focus:border-indigo-400 focus:bg-white focus:outline-none"
                    />
                  </div>
                  <div className="col-span-3">
                    <label className="mb-1 block text-[11px] font-medium text-zinc-500">所属分类</label>
                    <select
                      value={editCategory}
                      onChange={(e) => setEditCategory(e.target.value)}
                      className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-1.5 text-xs text-zinc-900 focus:border-indigo-400 focus:bg-white focus:outline-none"
                    >
                      {CATEGORIES.filter((c) => c !== '全部').map((c) => (
                        <option key={c} value={c}>
                          {c}
                        </option>
                      ))}
                    </select>
                  </div>
                  <div className="col-span-3">
                    <label className="mb-1 block text-[11px] font-medium text-zinc-500">文档编号（选填）</label>
                    <input
                      value={editSlug}
                      readOnly={editorMode === 'edit'}
                      onChange={(e) => setEditSlug(e.target.value)}
                      placeholder="留空自动生成"
                      className={cn(
                        'w-full rounded-xl border border-zinc-200 px-3 py-1.5 font-mono text-xs focus:border-indigo-400 focus:outline-none',
                        editorMode === 'edit' ? 'bg-zinc-100 text-zinc-500' : 'bg-zinc-50/50 text-zinc-900 focus:bg-white',
                      )}
                    />
                  </div>
                </div>

                <div className={cn('grid min-h-0 flex-1 overflow-hidden', splitPreview ? 'grid-cols-2 divide-x divide-zinc-200/80' : 'grid-cols-1')}>
                  <textarea
                    required
                    value={editContent}
                    onChange={(e) => setEditContent(e.target.value)}
                    placeholder="# 一级标题&#10;&#10;编写售后政策与服务说明，支持标题、列表、加粗与表格，保存后客服将实时生效..."
                    className="h-full w-full resize-none bg-white p-5 font-mono text-xs leading-relaxed text-zinc-800 focus:outline-none"
                  />
                  {splitPreview && (
                    <div className="h-full overflow-y-auto bg-[#F8F8FA] p-5">
                      <div className="mb-2 text-[11px] font-medium text-zinc-400">实时排版预览</div>
                      <div className="rounded-2xl border border-zinc-200/80 bg-white p-5 shadow-2xs">
                        {editContent.trim() ? (
                          <MarkdownBody content={editContent} />
                        ) : (
                          <p className="text-xs text-zinc-400">在左侧输入文档正文即可实时预览效果...</p>
                        )}
                      </div>
                    </div>
                  )}
                </div>
              </form>
            ) : activeDoc ? (
              <div className="flex-1 overflow-y-auto bg-white">
                <div className="mx-auto max-w-[740px] px-10 py-8">
                  <div className="flex items-start justify-between gap-4">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2 text-[11px] text-zinc-400">
                        <span>{activeDoc.category || '通用政策'}</span>
                        <span>·</span>
                        <span>{fileTypeLabel(activeDoc.file_type)}</span>
                        <span>·</span>
                        <span>更新于 {formatTime(activeDoc.updated_at)}</span>
                      </div>
                      <h2 className="mt-1.5 text-2xl font-semibold tracking-tight text-zinc-950">
                        {activeDoc.title}
                      </h2>
                    </div>

                    {isAdmin && (
                      <div className="flex shrink-0 items-center gap-1 pt-1">
                        <button
                          type="button"
                          onClick={() => startEdit(activeDoc)}
                          className="inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-xs font-medium text-zinc-600 transition hover:bg-zinc-100 hover:text-zinc-900"
                        >
                          <Pencil className="h-3.5 w-3.5" />
                          编辑
                        </button>
                        <button
                          type="button"
                          onClick={() => void handleDelete(activeDoc)}
                          title="删除文档"
                          className="inline-flex items-center gap-1 rounded-lg p-1.5 text-zinc-400 transition hover:bg-rose-50 hover:text-rose-600"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    )}
                  </div>

                  {/* Quiet Underline Sub-Tabs */}
                  <div className="mt-5 flex items-center gap-5 border-b border-zinc-100">
                    {[
                      { id: 'article' as const, label: '全文', icon: FileText },
                      { id: 'chunks' as const, label: `分段 (${chunks.length})`, icon: Layers },
                      { id: 'revisions' as const, label: `历史 (${revisions.length})`, icon: History },
                    ].map((st) => (
                      <button
                        key={st.id}
                        type="button"
                        onClick={() => setViewSubTab(st.id)}
                        className={cn(
                          'border-b-2 pb-2.5 text-xs font-medium transition-colors',
                          viewSubTab === st.id
                            ? 'border-zinc-900 text-zinc-900'
                            : 'border-transparent text-zinc-400 hover:text-zinc-700',
                        )}
                      >
                        {st.label}
                      </button>
                    ))}
                  </div>

                  <div className="pt-6">
                    {viewSubTab === 'article' && (
                      <div className="text-[14px] leading-7 text-zinc-800">
                        <MarkdownBody content={activeDoc.content} />
                      </div>
                    )}

                    {viewSubTab === 'chunks' && (
                      <div className="divide-y divide-zinc-100">
                        {chunks.map((c) => {
                          const isEditing = editingChunkId === c.id
                          return (
                            <div key={c.id} className="py-5 first:pt-0">
                              <div className="flex items-center justify-between">
                                <span className="text-[11px] font-medium text-zinc-400">
                                  段落 #{c.chunk_index + 1} · {c.content.length} 字
                                </span>
                                {isAdmin && !isEditing && (
                                  <button
                                    type="button"
                                    onClick={() => {
                                      setEditingChunkId(c.id)
                                      setEditingChunkText(c.content)
                                    }}
                                    className="text-xs font-medium text-zinc-500 hover:text-zinc-900"
                                  >
                                    微调此段
                                  </button>
                                )}
                              </div>
                              {isEditing ? (
                                <div className="mt-2.5 space-y-2">
                                  <textarea
                                    rows={5}
                                    value={editingChunkText}
                                    onChange={(e) => setEditingChunkText(e.target.value)}
                                    className="w-full rounded-xl border border-zinc-300 p-3 font-mono text-xs focus:border-zinc-500 focus:outline-none"
                                  />
                                  <div className="flex justify-end gap-2">
                                    <button
                                      type="button"
                                      onClick={() => setEditingChunkId(null)}
                                      className="rounded-lg px-3 py-1 text-xs text-zinc-500 hover:bg-zinc-100"
                                    >
                                      取消
                                    </button>
                                    <button
                                      type="button"
                                      onClick={() => void handleSaveChunk(c.id)}
                                      className="rounded-lg bg-zinc-900 px-3 py-1 text-xs font-medium text-white"
                                    >
                                      保存
                                    </button>
                                  </div>
                                </div>
                              ) : (
                                <div className="mt-2 text-sm text-zinc-700">
                                  <MarkdownBody content={c.content} />
                                </div>
                              )}
                            </div>
                          )
                        })}
                      </div>
                    )}

                    {viewSubTab === 'revisions' && (
                      <div className="divide-y divide-zinc-100">
                        {revisions.length === 0 ? (
                          <div className="py-12 text-center text-xs text-zinc-400">
                            暂无修改历史，保存编辑后将自动生成版本快照
                          </div>
                        ) : (
                          revisions.map((rev) => (
                            <div key={rev.id} className="py-4 first:pt-0">
                              <div className="flex items-center justify-between">
                                <div className="flex items-center gap-2 text-xs">
                                  <span className="font-medium text-zinc-900">{rev.title}</span>
                                  <span className="text-zinc-400">
                                    {new Date(rev.created_at).toLocaleString('zh-CN')}
                                  </span>
                                </div>
                                {isAdmin && (
                                  <button
                                    type="button"
                                    onClick={() => void handleRollback(rev)}
                                    className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-[11px] font-medium text-zinc-600 hover:bg-zinc-100 hover:text-zinc-900"
                                  >
                                    <RotateCcw className="h-3 w-3" />
                                    恢复此版本
                                  </button>
                                )}
                              </div>
                              <p className="mt-1.5 line-clamp-2 whitespace-pre-wrap text-xs text-zinc-500">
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
              <div className="flex flex-1 flex-col items-center justify-center gap-2 text-xs text-zinc-400">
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
            <div className="rounded-2xl border border-zinc-200/80 bg-white p-5 shadow-2xs">
              <form onSubmit={(e) => void handleSearch(e)} className="flex gap-2">
                <div className="relative flex-1">
                  <Search className="pointer-events-none absolute left-3.5 top-2.5 h-4 w-4 text-zinc-400" />
                  <input
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                    placeholder="模拟客户口语提问，测试语义理解 + 关键词混合命中效果（如：买回来盒子压坏了怎么办）"
                    className="w-full rounded-xl border border-zinc-200 bg-zinc-50/70 py-2 pl-10 pr-3 text-sm text-zinc-900 focus:border-indigo-400 focus:bg-white focus:outline-none"
                  />
                </div>
                <button
                  type="submit"
                  disabled={searching}
                  className="rounded-xl bg-zinc-900 px-5 py-2 text-xs font-medium text-white hover:bg-zinc-800 disabled:opacity-50"
                >
                  {searching ? '测试中...' : '测试命中'}
                </button>
              </form>

              <div className="mt-3 flex flex-wrap gap-1.5">
                {[
                  '退货运费险怎么赔付',
                  '包裹摔碎少配件了怎么理赔',
                  '公司报销怎么开增值税专票',
                  '蓝牙耳机拆封了可以退货吗',
                ].map((sample) => (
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
                    className="rounded-full bg-zinc-100 px-3 py-1 text-[11px] font-medium text-zinc-600 hover:bg-indigo-50 hover:text-indigo-700"
                  >
                    {sample}
                  </button>
                ))}
              </div>
            </div>

            {hits.length > 0 && (
              <div className="space-y-3">
                {hits.map((h, idx) => (
                  <div key={h.chunk_id} className="rounded-2xl border border-zinc-200/80 bg-white p-5 shadow-2xs">
                    <div className="flex flex-wrap items-center justify-between gap-3">
                      <div className="flex items-center gap-2">
                        <span className="flex h-5 w-5 items-center justify-center rounded-full bg-indigo-50 font-mono text-[11px] font-semibold text-indigo-700">
                          {idx + 1}
                        </span>
                        <span className="text-sm font-semibold text-zinc-900">{h.title}</span>
                        <span className="rounded-full bg-zinc-100 px-2 py-0.5 text-[10px] text-zinc-600">
                          {matchTypeLabel(h.match_type)}
                        </span>
                      </div>
                      <div className="flex items-center gap-3">
                        <span className="rounded-full bg-indigo-50 px-2.5 py-0.5 text-xs font-medium text-indigo-700 tabular-nums">
                          相关度 {h.score.toFixed(2)}
                        </span>
                        <button
                          type="button"
                          onClick={() => {
                            setActiveDocId(h.doc_id)
                            setEditorMode('view')
                            setViewSubTab('article')
                            setTab('docs')
                          }}
                          className="text-xs font-medium text-indigo-600 hover:underline"
                        >
                          查看原文档 →
                        </button>
                      </div>
                    </div>
                    <div className="mt-3 rounded-xl bg-zinc-50 p-3.5 text-xs leading-relaxed text-zinc-700">
                      <MarkdownBody content={h.content} />
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      )}

      {/* TAB 1.5: Knowledge Mining Loop (Thumbs-Down & Handoff Gaps -> One-Click KB Adoption) */}
      {tab === 'mining' && (
        <div className="flex-1 overflow-y-auto p-6">
          <div className="mx-auto max-w-4xl space-y-4">
            <div className="flex items-center justify-between border-b border-zinc-100 pb-4">
              <div>
                <h2 className="text-sm font-semibold text-zinc-900">待补充问题挖掘队列</h2>
                <p className="mt-0.5 text-xs text-zinc-500">
                  自动汇总访客点踩与转人工前的未解决提问，支持一键补充标准答案并触发向量+全文重索引
                </p>
              </div>
              <span className="text-xs text-zinc-400 tabular-nums">
                待处理 {miningItems.filter((i) => i.status === 'pending').length} 条
              </span>
            </div>

            {miningItems.length === 0 ? (
              <div className="rounded-2xl border border-dashed border-zinc-200 py-14 text-center text-xs text-zinc-400">
                当前暂无待挖掘的未命中或差评问题
              </div>
            ) : (
              <div className="divide-y divide-zinc-100 rounded-2xl border border-zinc-200/80 bg-white">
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
                            <span className="text-xs font-semibold text-zinc-900">
                              {item.question}
                            </span>
                            <span className="rounded-md bg-zinc-100 px-1.5 py-0.5 text-[10px] text-zinc-500">
                              {item.source_kind === 'thumbs_down'
                                ? '访客点踩'
                                : item.source_kind === 'handoff_gap'
                                  ? '转人工缺口'
                                  : '拒答未命中'}
                            </span>
                          </div>
                          {item.sample_reply && (
                            <p className="mt-1 line-clamp-2 text-[11px] text-zinc-500">
                              参考上下文：{item.sample_reply}
                            </p>
                          )}
                        </div>
                        {item.status === 'pending' ? (
                          <div className="flex items-center gap-1.5">
                            <button
                              type="button"
                              onClick={() => {
                                setAdoptingId(isEditing ? null : item.id)
                                setAdoptAnswer(
                                  `# ${item.question}\n\n## 标准答复口径\n请在此填写经核实的官方处理规则与操作指引。`,
                                )
                              }}
                              className="rounded-lg bg-zinc-900 px-2.5 py-1 text-[11px] font-medium text-white hover:bg-zinc-800"
                            >
                              {isEditing ? '收起' : '采纳入库'}
                            </button>
                            <button
                              type="button"
                              onClick={async () => {
                                await deskApi.ignoreMiningItem(token, item.id)
                                await refresh()
                              }}
                              className="rounded-lg px-2 py-1 text-[11px] text-zinc-400 hover:bg-zinc-100 hover:text-zinc-700"
                            >
                              忽略
                            </button>
                          </div>
                        ) : (
                          <span className="text-[11px] text-zinc-400">
                            {item.status === 'adopted' ? '已采纳入库' : '已忽略'}
                          </span>
                        )}
                      </div>

                      {isEditing && (
                        <div className="mt-3 space-y-2 rounded-xl bg-zinc-50 p-3">
                          <textarea
                            rows={4}
                            value={adoptAnswer}
                            onChange={(e) => setAdoptAnswer(e.target.value)}
                            className="w-full rounded-lg border border-zinc-200 bg-white p-2.5 text-xs text-zinc-800 focus:border-zinc-400 focus:outline-none"
                          />
                          <div className="flex justify-end gap-2">
                            <button
                              type="button"
                              onClick={() => setAdoptingId(null)}
                              className="rounded-lg px-2.5 py-1 text-xs text-zinc-500 hover:bg-zinc-200/60"
                            >
                              取消
                            </button>
                            <button
                              type="button"
                              disabled={!adoptAnswer.trim()}
                              onClick={async () => {
                                await deskApi.adoptMiningItem(token, item.id, {
                                  title: `常见问题：${item.question.slice(0, 28)}`,
                                  category: '通用政策',
                                  content: adoptAnswer.trim(),
                                })
                                setAdoptingId(null)
                                setNotice('已采纳并发布至知识库，立即可检索命中')
                                await refresh()
                              }}
                              className="rounded-lg bg-zinc-900 px-3 py-1 text-xs font-medium text-white hover:bg-zinc-800 disabled:opacity-40"
                            >
                              发布并重建索引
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

      {/* TAB 3: Loaded Service Playbooks */}
      {tab === 'skills' && (
        <div className="flex-1 overflow-y-auto p-6">
          <div className="mx-auto grid max-w-4xl gap-4 sm:grid-cols-3">
            {skills.map((s) => (
              <div key={s.name} className="rounded-2xl border border-zinc-200/80 bg-white p-5 shadow-2xs">
                <div className="flex items-center gap-2">
                  <Sparkles className="h-4 w-4 text-indigo-600" />
                  <span className="text-xs font-semibold text-zinc-900">{s.name}</span>
                </div>
                <p className="mt-2 text-xs leading-relaxed text-zinc-500">{s.description}</p>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}

function fileTypeLabel(ft?: string): string {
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
      return '纯文本'
    default:
      return '文档'
  }
}

function matchTypeLabel(mt?: KnowledgeSearchHit['match_type']): string {
  switch (mt) {
    case 'hybrid':
      return '语义+关键词双命中'
    case 'semantic':
      return '语义理解命中'
    default:
      return '关键词命中'
  }
}

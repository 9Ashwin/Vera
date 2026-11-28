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
import type {
  KnowledgeChunk,
  KnowledgeDoc,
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
  const isAdmin = operator?.role === 'admin'

  const [tab, setTab] = useState<'docs' | 'search' | 'skills'>('docs')
  const [docs, setDocs] = useState<KnowledgeDoc[]>([])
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
    const [d, s] = await Promise.all([deskApi.listKnowledge(token), deskApi.listSkills(token)])
    setDocs(d)
    setSkills(s)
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
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-[#F8F8FA]">
      {/* Header */}
      <header className="border-b border-zinc-200/80 bg-white px-6 py-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="flex items-center gap-2 text-base font-semibold tracking-tight text-zinc-900">
              <BookOpen className="h-5 w-5 text-indigo-600" />
              知识库与服务规程
            </h1>
            <p className="mt-0.5 text-xs text-zinc-500">
              支持 PDF / Word / Excel / Markdown 多格式导入、分类管理、分段微调、历史回滚与问答命中测试
            </p>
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
                className="inline-flex items-center gap-1.5 rounded-xl border border-zinc-200 bg-white px-3 py-2 text-xs font-medium text-zinc-700 transition-colors hover:bg-zinc-50 disabled:opacity-50"
              >
                <Upload className="h-3.5 w-3.5 text-indigo-600" />
                {uploading ? '解析导入中...' : '导入 PDF / Word / Excel / MD'}
              </button>
              <button
                type="button"
                onClick={startCreate}
                className="inline-flex items-center gap-1.5 rounded-xl bg-zinc-900 px-3.5 py-2 text-xs font-medium text-white transition-colors hover:bg-zinc-800"
              >
                <FilePlus2 className="h-3.5 w-3.5" />
                新建文档
              </button>
            </div>
          )}
        </div>

        {/* Sub-Tabs */}
        <div className="mt-4 flex items-center gap-1.5">
          {[
            { id: 'docs' as const, label: `政策文档 (${docs.length})` },
            { id: 'search' as const, label: '命中测试' },
            { id: 'skills' as const, label: `服务流程 (${skills.length})` },
          ].map((t) => (
            <button
              key={t.id}
              type="button"
              onClick={() => setTab(t.id)}
              className={cn(
                'rounded-lg px-3 py-1.5 text-xs font-medium transition-colors',
                tab === t.id
                  ? 'bg-zinc-900 text-white'
                  : 'bg-zinc-100 text-zinc-600 hover:bg-zinc-200',
              )}
            >
              {t.label}
            </button>
          ))}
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

      {/* TAB 1: Documents Library */}
      {tab === 'docs' && (
        <div className="grid min-h-0 flex-1 grid-cols-12 overflow-hidden">
          {/* Left Document List */}
          <aside className="col-span-4 flex min-h-0 flex-col border-r border-zinc-200/80 bg-white">
            <div className="space-y-2 border-b border-zinc-100 p-3">
              <div className="relative">
                <Search className="pointer-events-none absolute left-3 top-2.5 h-3.5 w-3.5 text-zinc-400" />
                <input
                  value={docFilter}
                  onChange={(e) => setDocFilter(e.target.value)}
                  placeholder="搜索文档标题或正文..."
                  className="w-full rounded-xl border border-zinc-200 bg-zinc-50/70 py-1.5 pl-8 pr-3 text-xs text-zinc-800 placeholder:text-zinc-400 focus:border-indigo-400 focus:bg-white focus:outline-none"
                />
              </div>
              <div className="flex flex-wrap gap-1">
                {CATEGORIES.map((cat) => (
                  <button
                    key={cat}
                    type="button"
                    onClick={() => setActiveCategory(cat)}
                    className={cn(
                      'rounded-full px-2.5 py-0.5 text-[11px] font-medium transition',
                      activeCategory === cat
                        ? 'bg-indigo-600 text-white'
                        : 'bg-zinc-100 text-zinc-600 hover:bg-zinc-200',
                    )}
                  >
                    {cat}
                  </button>
                ))}
              </div>
            </div>
            <div className="flex-1 divide-y divide-zinc-100 overflow-y-auto">
              {filteredDocs.length === 0 ? (
                <div className="p-8 text-center text-xs text-zinc-400">暂无匹配的政策文档</div>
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
                        'w-full px-4 py-3.5 text-left transition-colors',
                        selected ? 'bg-indigo-50/60' : 'hover:bg-zinc-50',
                      )}
                    >
                      <div className="flex items-start justify-between gap-2">
                        <span className="line-clamp-1 text-xs font-semibold text-zinc-900">
                          {d.title}
                        </span>
                        <span className="shrink-0 rounded-full bg-zinc-100 px-2 py-0.5 text-[10px] text-zinc-500">
                          {d.category || '通用政策'}
                        </span>
                      </div>
                      <p className="mt-1 line-clamp-2 text-[11px] leading-relaxed text-zinc-500">
                        {d.content}
                      </p>
                      <div className="mt-1.5 flex items-center justify-between text-[10px] text-zinc-400">
                        <span>{d.content.length} 字 · {fileTypeLabel(d.file_type)}</span>
                        <span className="shrink-0 tabular-nums">更新于 {formatTime(d.updated_at)}</span>
                      </div>
                    </button>
                  )
                })
              )}
            </div>
          </aside>

          {/* Right Document Reader / Split Editor / Chunks / Revisions */}
          <section className="col-span-8 flex min-h-0 flex-col overflow-hidden bg-[#F8F8FA]">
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
              <>
                <div className="border-b border-zinc-200/80 bg-white px-6 py-4">
                  <div className="flex items-center justify-between gap-4">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <FileText className="h-4 w-4 text-indigo-600" />
                        <h2 className="truncate text-base font-semibold text-zinc-900">{activeDoc.title}</h2>
                        <span className="rounded-full bg-indigo-50 px-2.5 py-0.5 text-[11px] font-medium text-indigo-700">
                          {activeDoc.category || '通用政策'}
                        </span>
                      </div>
                      <div className="mt-1 flex flex-wrap items-center gap-3 text-[11px] text-zinc-400">
                        <span>来源：{activeDoc.source === 'seed' ? '系统内置' : '人工维护'}</span>
                        <span>格式：{fileTypeLabel(activeDoc.file_type)}</span>
                        <span>{activeDoc.content.length} 字符</span>
                        <span>更新于 {new Date(activeDoc.updated_at).toLocaleString('zh-CN')}</span>
                      </div>
                    </div>
                    {isAdmin && (
                      <div className="flex shrink-0 items-center gap-2">
                        <button
                          type="button"
                          onClick={() => startEdit(activeDoc)}
                          className="inline-flex items-center gap-1.5 rounded-xl bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-zinc-800"
                        >
                          <Pencil className="h-3.5 w-3.5" />
                          编辑文档
                        </button>
                        <button
                          type="button"
                          onClick={() => void handleDelete(activeDoc)}
                          className="inline-flex items-center gap-1 rounded-xl border border-rose-200 bg-rose-50 px-3 py-1.5 text-xs font-medium text-rose-700 hover:bg-rose-100"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                          删除
                        </button>
                      </div>
                    )}
                  </div>

                  {/* Document View Sub-Tabs: Full Article / Chunks / Revision History */}
                  <div className="mt-3 flex items-center gap-1.5">
                    {[
                      { id: 'article' as const, label: '全文阅读', icon: FileText },
                      { id: 'chunks' as const, label: `切分段落 (${chunks.length})`, icon: Layers },
                      { id: 'revisions' as const, label: `历史版本 (${revisions.length})`, icon: History },
                    ].map((st) => {
                      const Icon = st.icon
                      return (
                        <button
                          key={st.id}
                          type="button"
                          onClick={() => setViewSubTab(st.id)}
                          className={cn(
                            'inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-[11px] font-medium transition',
                            viewSubTab === st.id
                              ? 'bg-indigo-50 text-indigo-700'
                              : 'text-zinc-500 hover:bg-zinc-100 hover:text-zinc-800',
                          )}
                        >
                          <Icon className="h-3 w-3" />
                          {st.label}
                        </button>
                      )
                    })}
                  </div>
                </div>

                <div className="flex-1 overflow-y-auto p-6">
                  {viewSubTab === 'article' && (
                    <div className="mx-auto max-w-3xl rounded-2xl border border-zinc-200/80 bg-white p-7 shadow-2xs">
                      <MarkdownBody content={activeDoc.content} />
                    </div>
                  )}

                  {viewSubTab === 'chunks' && (
                    <div className="mx-auto max-w-3xl space-y-3">
                      <p className="text-xs text-zinc-500">
                        客服问答时会按以下段落精确匹配政策条款，管理员可直接微调单段内容并即时生效。
                      </p>
                      {chunks.map((c) => {
                        const isEditing = editingChunkId === c.id
                        return (
                          <div key={c.id} className="rounded-2xl border border-zinc-200/80 bg-white p-4 shadow-2xs">
                            <div className="flex items-center justify-between">
                              <span className="rounded-full bg-zinc-100 px-2.5 py-0.5 text-[11px] font-medium text-zinc-600">
                                段落 #{c.chunk_index + 1} · {c.content.length} 字
                              </span>
                              {isAdmin && !isEditing && (
                                <button
                                  type="button"
                                  onClick={() => {
                                    setEditingChunkId(c.id)
                                    setEditingChunkText(c.content)
                                  }}
                                  className="text-xs font-medium text-indigo-600 hover:underline"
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
                                  className="w-full rounded-xl border border-indigo-300 p-3 font-mono text-xs focus:outline-none"
                                />
                                <div className="flex justify-end gap-2">
                                  <button
                                    type="button"
                                    onClick={() => setEditingChunkId(null)}
                                    className="rounded-lg border border-zinc-200 px-3 py-1 text-xs text-zinc-600"
                                  >
                                    取消
                                  </button>
                                  <button
                                    type="button"
                                    onClick={() => void handleSaveChunk(c.id)}
                                    className="rounded-lg bg-zinc-900 px-3 py-1 text-xs font-medium text-white"
                                  >
                                    保存段落
                                  </button>
                                </div>
                              </div>
                            ) : (
                              <div className="mt-2.5 text-xs text-zinc-700">
                                <MarkdownBody content={c.content} />
                              </div>
                            )}
                          </div>
                        )
                      })}
                    </div>
                  )}

                  {viewSubTab === 'revisions' && (
                    <div className="mx-auto max-w-3xl space-y-3">
                      {revisions.length === 0 ? (
                        <div className="rounded-2xl border border-dashed border-zinc-200 bg-white py-10 text-center text-xs text-zinc-400">
                          暂无人工修改历史；保存编辑后将自动保留版本快照，支持一键回滚
                        </div>
                      ) : (
                        revisions.map((rev) => (
                          <div key={rev.id} className="rounded-2xl border border-zinc-200/80 bg-white p-4 shadow-2xs">
                            <div className="flex items-center justify-between">
                              <div className="flex items-center gap-2 text-xs">
                                <span className="font-semibold text-zinc-900">{rev.title}</span>
                                <span className="text-zinc-400">
                                  保存于 {new Date(rev.created_at).toLocaleString('zh-CN')}
                                </span>
                              </div>
                              {isAdmin && (
                                <button
                                  type="button"
                                  onClick={() => void handleRollback(rev)}
                                  className="inline-flex items-center gap-1 rounded-lg border border-indigo-200 bg-indigo-50 px-2.5 py-1 text-[11px] font-medium text-indigo-700 hover:bg-indigo-100"
                                >
                                  <RotateCcw className="h-3 w-3" />
                                  恢复此版本
                                </button>
                              )}
                            </div>
                            <p className="mt-2 line-clamp-3 whitespace-pre-wrap text-xs text-zinc-500">
                              {rev.content}
                            </p>
                          </div>
                        ))
                      )}
                    </div>
                  )}
                </div>
              </>
            ) : (
              <div className="flex flex-1 flex-col items-center justify-center gap-2 text-xs text-zinc-400">
                <BookOpen className="h-8 w-8 opacity-40" />
                <span>从左侧选择一篇政策文档查看全文，或点击右上角新建/导入文档</span>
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

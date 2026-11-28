import { useCallback, useEffect, useRef, useState } from 'react'
import { useOutletContext } from 'react-router-dom'
import {
  BookOpen,
  CheckCircle2,
  Eye,
  FilePlus2,
  FileText,
  Pencil,
  Save,
  Search,
  Sparkles,
  Trash2,
  Upload,
  X,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import type { KnowledgeDoc, KnowledgeSearchHit, Principal, SkillSummary } from '@/lib/types'
import { cn, formatTime } from '@/components/ui'
import { MarkdownBody } from '@/components/MarkdownMessage'

interface DeskContext {
  token: string
  operator: Principal | null
}

export function DeskKnowledgePage() {
  const { token, operator } = useOutletContext<DeskContext>()
  const [tab, setTab] = useState<'docs' | 'search' | 'skills'>('docs')
  const [docs, setDocs] = useState<KnowledgeDoc[]>([])
  const [skills, setSkills] = useState<SkillSummary[]>([])
  const [docFilter, setDocFilter] = useState('')
  const [activeDocId, setActiveDocId] = useState('')

  // Editor state (works for both Create New and Edit Existing)
  const [editorMode, setEditorMode] = useState<'view' | 'edit' | 'create'>('view')
  const [splitPreview, setSplitPreview] = useState(true)
  const [editTitle, setEditTitle] = useState('')
  const [editSlug, setEditSlug] = useState('')
  const [editContent, setEditContent] = useState('')
  const [saving, setSaving] = useState(false)
  const [notice, setNotice] = useState<string | null>(null)
  const [errorMsg, setErrorMsg] = useState<string | null>(null)

  // BM25 Search state
  const [query, setQuery] = useState('')
  const [hits, setHits] = useState<KnowledgeSearchHit[]>([])
  const [searching, setSearching] = useState(false)

  const fileInputRef = useRef<HTMLInputElement>(null)
  const isAdmin = operator?.role === 'admin'

  const refresh = useCallback(async () => {
    if (!token) return
    const [d, s] = await Promise.all([deskApi.listKnowledge(token), deskApi.listSkills(token)])
    setDocs(d)
    setSkills(s)
    if (d.length > 0 && (!activeDocId || !d.some((item) => item.id === activeDocId))) {
      setActiveDocId(d[0].id)
    }
  }, [token, activeDocId])

  useEffect(() => {
    void refresh()
  }, [refresh])

  const activeDoc = docs.find((d) => d.id === activeDocId) ?? null

  const startCreate = () => {
    setTab('docs')
    setEditorMode('create')
    setEditTitle('')
    setEditSlug('')
    setEditContent('')
    setNotice(null)
    setErrorMsg(null)
  }

  const startEdit = (doc: KnowledgeDoc) => {
    setActiveDocId(doc.id)
    setEditorMode('edit')
    setEditTitle(doc.title)
    setEditSlug(doc.slug)
    setEditContent(doc.content)
    setNotice(null)
    setErrorMsg(null)
  }

  const handleFileImport = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file) return
    try {
      const text = await file.text()
      const baseName = file.name.replace(/\.(md|markdown|txt)$/i, '')
      const slugGuess = baseName
        .toLowerCase()
        .replace(/[^a-z0-9\u4e00-\u9fa5-]+/g, '-')
        .replace(/^-+|-+$/g, '')
      setTab('docs')
      setEditorMode('create')
      setEditTitle(baseName)
      setEditSlug(slugGuess || `doc-${Date.now().toString(36)}`)
      setEditContent(text)
      setNotice(`已导入文件「${file.name}」，可预览修改后点击保存`)
      setErrorMsg(null)
    } finally {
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
      )
      await refresh()
      setActiveDocId(saved.id)
      setEditorMode('view')
      setNotice(`文档「${saved.title}」已保存并同步生效`)
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : '保存失败')
    } finally {
      setSaving(false)
    }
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
    const q = docFilter.trim().toLowerCase()
    if (!q) return true
    return (
      d.title.toLowerCase().includes(q) ||
      d.slug.toLowerCase().includes(q) ||
      d.content.toLowerCase().includes(q)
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
              统一管理售后政策与业务文档，支持在线阅读、分屏编辑、本地导入与问答命中测试
            </p>
          </div>
          {isAdmin && (
            <div className="flex items-center gap-2">
              <input
                ref={fileInputRef}
                type="file"
                accept=".md,.markdown,.txt"
                onChange={(e) => void handleFileImport(e)}
                className="hidden"
              />
              <button
                type="button"
                onClick={() => fileInputRef.current?.click()}
                className="inline-flex items-center gap-1.5 rounded-xl border border-zinc-200 bg-white px-3 py-2 text-xs font-medium text-zinc-700 transition-colors hover:bg-zinc-50"
              >
                <Upload className="h-3.5 w-3.5 text-indigo-600" />
                导入 .md / .txt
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

        {notice && (
          <div className="mt-3 flex items-center justify-between rounded-xl border border-indigo-200 bg-indigo-50/70 px-3.5 py-2 text-xs text-indigo-900">
            <span className="flex items-center gap-1.5">
              <CheckCircle2 className="h-3.5 w-3.5 text-indigo-600" />
              {notice}
            </span>
            <button type="button" onClick={() => setNotice(null)} className="text-indigo-500 hover:text-indigo-800">
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        )}
        {errorMsg && (
          <div className="mt-3 rounded-xl border border-rose-200 bg-rose-50 px-3.5 py-2 text-xs text-rose-700">
            {errorMsg}
          </div>
        )}
      </header>

      {/* TAB 1: Split Master-Detail Document Viewer & Editor */}
      {tab === 'docs' && (
        <div className="grid min-h-0 flex-1 grid-cols-12 overflow-hidden">
          {/* Left Document List */}
          <aside className="col-span-4 flex min-h-0 flex-col border-r border-zinc-200/80 bg-white">
            <div className="border-b border-zinc-100 p-3">
              <div className="relative">
                <Search className="pointer-events-none absolute left-3 top-2.5 h-3.5 w-3.5 text-zinc-400" />
                <input
                  value={docFilter}
                  onChange={(e) => setDocFilter(e.target.value)}
                  placeholder="搜索文档标题或正文..."
                  className="w-full rounded-xl border border-zinc-200 bg-zinc-50/70 py-1.5 pl-8 pr-3 text-xs text-zinc-800 placeholder:text-zinc-400 focus:border-indigo-400 focus:bg-white focus:outline-none"
                />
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
                          {d.source === 'seed' ? '内置' : '自建'}
                        </span>
                      </div>
                      <p className="mt-1 line-clamp-2 text-[11px] leading-relaxed text-zinc-500">
                        {d.content}
                      </p>
                      <div className="mt-1.5 flex items-center justify-between text-[10px] text-zinc-400">
                        <span>{d.content.length} 字</span>
                        <span className="shrink-0 tabular-nums">更新于 {formatTime(d.updated_at)}</span>
                      </div>
                    </button>
                  )
                })
              )}
            </div>
          </aside>

          {/* Right Document Reader / Split Markdown Editor */}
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

                <div className="grid grid-cols-2 gap-3 border-b border-zinc-200/80 bg-white px-5 py-3">
                  <div>
                    <label className="mb-1 block text-[11px] font-medium text-zinc-500">文档标题</label>
                    <input
                      required
                      value={editTitle}
                      onChange={(e) => setEditTitle(e.target.value)}
                      placeholder="例如：保价服务与价保赔付规则"
                      className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-1.5 text-sm text-zinc-900 focus:border-indigo-400 focus:bg-white focus:outline-none"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-[11px] font-medium text-zinc-500">
                      文档编号{editorMode === 'edit' ? '（不可修改）' : '（可选，留空自动生成）'}
                    </label>
                    <input
                      value={editSlug}
                      readOnly={editorMode === 'edit'}
                      onChange={(e) => setEditSlug(e.target.value)}
                      placeholder="例如：price-protection-policy"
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
                <div className="flex items-center justify-between gap-4 border-b border-zinc-200/80 bg-white px-6 py-4">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <FileText className="h-4 w-4 text-indigo-600" />
                      <h2 className="truncate text-base font-semibold text-zinc-900">{activeDoc.title}</h2>
                    </div>
                    <div className="mt-1 flex flex-wrap items-center gap-3 text-[11px] text-zinc-400">
                      <span>来源：{activeDoc.source === 'seed' ? '系统内置' : '人工维护'}</span>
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

                <div className="flex-1 overflow-y-auto p-6">
                  <div className="mx-auto max-w-3xl rounded-2xl border border-zinc-200/80 bg-white p-7 shadow-2xs">
                    <MarkdownBody content={activeDoc.content} />
                  </div>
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
                    placeholder="模拟客户提问，测试知识库命中效果（如：退货运费险怎么赔付、包裹运输破损怎么理赔）"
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
                {['退货运费险怎么赔付', '包裹运输破损怎么理赔', '签收后怎么补开电子发票', '七天无理由退货条件'].map((sample) => (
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
                    <div className="flex items-center justify-between gap-3">
                      <div className="flex items-center gap-2">
                        <span className="flex h-5 w-5 items-center justify-center rounded-full bg-indigo-50 font-mono text-[11px] font-semibold text-indigo-700">
                          {idx + 1}
                        </span>
                        <span className="text-sm font-semibold text-zinc-900">{h.title}</span>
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

      {/* TAB 3: Loaded SOP Skills */}
      {tab === 'skills' && (
        <div className="flex-1 overflow-y-auto p-6">
          <div className="mx-auto grid max-w-4xl gap-4 sm:grid-cols-3">
            {skills.map((s) => (
              <div key={s.name} className="rounded-2xl border border-zinc-200/80 bg-white p-5 shadow-2xs">
                <div className="flex items-center gap-2">
                  <Sparkles className="h-4 w-4 text-indigo-600" />
                  <span className="font-mono text-xs font-semibold text-zinc-900">{s.name}</span>
                </div>
                <p className="mt-2 text-xs leading-relaxed text-zinc-600">{s.description}</p>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}

import { useCallback, useEffect, useState } from 'react'
import { useOutletContext } from 'react-router-dom'
import { BookOpen, FilePlus2, Search, Sparkles, Trash2 } from 'lucide-react'
import { deskApi } from '@/lib/api'
import type { KnowledgeDoc, KnowledgeSearchHit, Principal, SkillSummary } from '@/lib/types'

interface DeskContext {
  token: string
  operator: Principal | null
}

export function DeskKnowledgePage() {
  const { token, operator } = useOutletContext<DeskContext>()
  const [docs, setDocs] = useState<KnowledgeDoc[]>([])
  const [skills, setSkills] = useState<SkillSummary[]>([])
  const [query, setQuery] = useState('')
  const [hits, setHits] = useState<KnowledgeSearchHit[]>([])
  const [title, setTitle] = useState('')
  const [slug, setSlug] = useState('')
  const [content, setContent] = useState('')
  const [showNew, setShowNew] = useState(false)

  const refresh = useCallback(async () => {
    if (!token) return
    const [d, s] = await Promise.all([deskApi.listKnowledge(token), deskApi.listSkills(token)])
    setDocs(d)
    setSkills(s)
  }, [token])

  useEffect(() => {
    void refresh()
  }, [refresh])

  const handleSearch = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!query.trim()) return
    const res = await deskApi.searchKnowledge(token, query.trim())
    setHits(res)
  }

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    await deskApi.upsertKnowledge(token, title, slug, content)
    setTitle('')
    setSlug('')
    setContent('')
    setShowNew(false)
    await refresh()
  }

  const handleDelete = async (id: string) => {
    await deskApi.deleteKnowledge(token, id)
    await refresh()
  }

  return (
    <div className="h-full overflow-y-auto p-6">
      <div className="mx-auto max-w-5xl space-y-6">
        <div className="flex items-center justify-between">
          <div>
            <h1 className="text-lg font-semibold text-slate-900">知识库与 Operating Procedures</h1>
            <p className="mt-0.5 text-xs text-slate-500">
              ParadeDB BM25 全文检索（零向量模型依赖，预留 pgvector 升级口） + MAF fsskills 按需加载 SOP
            </p>
          </div>
          {operator?.role === 'admin' && (
            <button
              type="button"
              onClick={() => setShowNew((v) => !v)}
              className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-3.5 py-2 text-xs font-medium text-white hover:bg-teal-800"
            >
              <FilePlus2 className="h-3.5 w-3.5" />
              新增政策文档
            </button>
          )}
        </div>

        {/* Create Doc Form */}
        {showNew && (
          <form
            onSubmit={(e) => void handleCreate(e)}
            className="space-y-3 rounded-xl border border-teal-200 bg-white p-4"
          >
            <div className="grid gap-3 sm:grid-cols-2">
              <input
                required
                placeholder="文档标题（如：保价服务规则）"
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                className="rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-teal-600 focus:outline-none"
              />
              <input
                placeholder="Slug（可选，如 price-protection）"
                value={slug}
                onChange={(e) => setSlug(e.target.value)}
                className="rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-teal-600 focus:outline-none"
              />
            </div>
            <textarea
              required
              rows={4}
              placeholder="输入 Markdown 政策正文..."
              value={content}
              onChange={(e) => setContent(e.target.value)}
              className="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-teal-600 focus:outline-none"
            />
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setShowNew(false)}
                className="rounded-lg border border-slate-200 px-3 py-1.5 text-xs text-slate-600"
              >
                取消
              </button>
              <button
                type="submit"
                className="rounded-lg bg-teal-700 px-4 py-1.5 text-xs font-medium text-white hover:bg-teal-800"
              >
                保存并重建索引
              </button>
            </div>
          </form>
        )}

        {/* BM25 Search Tester */}
        <div className="rounded-xl border border-slate-200 bg-white p-4">
          <form onSubmit={(e) => void handleSearch(e)} className="flex gap-2">
            <div className="relative flex-1">
              <Search className="pointer-events-none absolute left-3 top-2.5 h-4 w-4 text-slate-400" />
              <input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="测试 ParadeDB BM25 政策检索（例如：运费险怎么赔、七天无理由、增值税专用发票）"
                className="w-full rounded-lg border border-slate-300 py-2 pl-9 pr-3 text-sm focus:border-teal-600 focus:outline-none"
              />
            </div>
            <button
              type="submit"
              className="rounded-lg bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
            >
              检索测试
            </button>
          </form>
          {hits.length > 0 && (
            <div className="mt-3 space-y-2">
              {hits.map((h) => (
                <div key={h.chunk_id} className="rounded-lg border border-slate-200 bg-slate-50 p-3 text-xs">
                  <div className="flex items-center justify-between font-semibold text-slate-900">
                    <span>{h.title}</span>
                    <span className="font-mono text-[11px] text-teal-700 tabular-nums">
                      score: {h.score.toFixed(3)}
                    </span>
                  </div>
                  <p className="mt-1 whitespace-pre-wrap text-slate-600">{h.content}</p>
                </div>
              ))}
            </div>
          )}
        </div>

        {/* Loaded Operating Procedures (MAF fsskills) */}
        <div>
          <h2 className="mb-2.5 flex items-center gap-1.5 text-sm font-semibold text-slate-900">
            <Sparkles className="h-4 w-4 text-teal-700" />
            已加载的 Operating Procedures（MAF Skills）
          </h2>
          <div className="grid gap-3 sm:grid-cols-3">
            {skills.map((s) => (
              <div key={s.name} className="rounded-xl border border-slate-200 bg-white p-4">
                <div className="font-mono text-xs font-semibold text-teal-800">{s.name}</div>
                <p className="mt-1 text-xs leading-relaxed text-slate-600">{s.description}</p>
              </div>
            ))}
          </div>
        </div>

        {/* Policy Docs Table */}
        <div>
          <h2 className="mb-2.5 flex items-center gap-1.5 text-sm font-semibold text-slate-900">
            <BookOpen className="h-4 w-4 text-slate-700" />
            政策文档 ({docs.length})
          </h2>
          <div className="space-y-2.5">
            {docs.map((d) => (
              <div key={d.id} className="rounded-xl border border-slate-200 bg-white p-4">
                <div className="flex items-start justify-between gap-4">
                  <div>
                    <div className="text-sm font-semibold text-slate-900">{d.title}</div>
                    <div className="mt-0.5 font-mono text-[11px] text-slate-400">
                      {d.slug} · source: {d.source}
                    </div>
                  </div>
                  {operator?.role === 'admin' && (
                    <button
                      type="button"
                      onClick={() => void handleDelete(d.id)}
                      className="rounded-md p-1.5 text-slate-400 hover:bg-rose-50 hover:text-rose-700"
                      title="删除文档"
                    >
                      <Trash2 className="h-4 w-4" />
                    </button>
                  )}
                </div>
                <p className="mt-2 line-clamp-3 whitespace-pre-wrap text-xs leading-relaxed text-slate-600">
                  {d.content}
                </p>
              </div>
            ))}
          </div>
        </div>
      </div>
    </div>
  )
}

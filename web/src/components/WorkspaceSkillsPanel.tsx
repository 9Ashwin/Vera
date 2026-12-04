import { useState } from 'react'
import { Pencil, Plus, Sparkles, Trash2, X } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { Switch } from '@vera/ui'
import { MarkdownBody } from '@/components/MarkdownMessage'
import type { WorkspaceSkill } from '@/lib/types'

interface WorkspaceSkillsPanelProps {
  token: string
  isAdmin: boolean
  skills: WorkspaceSkill[]
  onChanged: () => Promise<void>
  onNotice: (msg: string) => void
}

export function WorkspaceSkillsPanel({
  token,
  isAdmin,
  skills,
  onChanged,
  onNotice,
}: WorkspaceSkillsPanelProps) {
  const { t } = useI18n()
  const [editing, setEditing] = useState(false)
  const [saving, setSaving] = useState(false)
  const [slug, setSlug] = useState('')
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [content, setContent] = useState('')
  const [enabled, setEnabled] = useState(true)

  const openCreate = () => {
    setSlug('')
    setName('')
    setDescription('')
    setContent('# SOP Playbook\n\n1. Verify order status first.\n2. Quote the exact store policy.\n3. Escalate edge cases to a human specialist.')
    setEnabled(true)
    setEditing(true)
  }

  const openEdit = (s: WorkspaceSkill) => {
    setSlug(s.slug)
    setName(s.name)
    setDescription(s.description)
    setContent(s.content)
    setEnabled(s.enabled)
    setEditing(true)
  }

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!slug.trim() || !name.trim() || !content.trim() || saving) return
    setSaving(true)
    try {
      const saved = await deskApi.upsertWorkspaceSkill(token, {
        slug: slug.trim(),
        name: name.trim(),
        description: description.trim(),
        content: content.trim(),
        enabled,
      })
      setEditing(false)
      onNotice(t('knowledge.skillSaved', { name: saved.name }))
      await onChanged()
    } finally {
      setSaving(false)
    }
  }

  const handleToggle = async (s: WorkspaceSkill) => {
    await deskApi.upsertWorkspaceSkill(token, {
      slug: s.slug,
      name: s.name,
      description: s.description,
      content: s.content,
      enabled: !s.enabled,
    })
    await onChanged()
  }

  const handleDelete = async (s: WorkspaceSkill) => {
    if (!window.confirm(t('knowledge.skillDeleteConfirm', { name: s.name }))) return
    await deskApi.deleteWorkspaceSkill(token, s.id)
    onNotice(t('knowledge.skillDeleted'))
    await onChanged()
  }

  return (
    <div className="flex-1 overflow-y-auto p-6">
      <div className="mx-auto max-w-4xl space-y-5">
        <div className="flex items-start justify-between gap-4 border-b border-zinc-100 pb-4">
          <div>
            <h2 className="text-sm font-semibold text-zinc-900">{t('knowledge.skillsTitle')}</h2>
            <p className="mt-0.5 text-xs text-zinc-500">{t('knowledge.skillsDesc')}</p>
          </div>
          {isAdmin && !editing && (
            <button
              type="button"
              onClick={openCreate}
              className="inline-flex shrink-0 items-center gap-1.5 rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-zinc-800"
            >
              <Plus className="h-3.5 w-3.5" />
              {t('knowledge.newSkill')}
            </button>
          )}
        </div>

        {editing && (
          <form
            onSubmit={(e) => void handleSave(e)}
            className="space-y-3 rounded-2xl border border-zinc-200 bg-[#FAFAFA]/80 p-5 text-xs"
          >
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-semibold text-zinc-900">
                {skills.some((s) => s.slug === slug) ? t('knowledge.editSkill') : t('knowledge.newSkill')}
              </h3>
              <button
                type="button"
                onClick={() => setEditing(false)}
                className="rounded p-1 text-zinc-400 hover:bg-zinc-200/60"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label className="mb-1 block font-medium text-zinc-700">{t('knowledge.skillSlug')}</label>
                <input
                  required
                  value={slug}
                  onChange={(e) => setSlug(e.target.value)}
                  placeholder="damaged-item-claim"
                  className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-1.5 font-mono text-xs focus:border-zinc-400 focus:outline-none"
                />
              </div>
              <div>
                <label className="mb-1 block font-medium text-zinc-700">{t('knowledge.skillName')}</label>
                <input
                  required
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs focus:border-zinc-400 focus:outline-none"
                />
              </div>
            </div>
            <div>
              <label className="mb-1 block font-medium text-zinc-700">{t('knowledge.skillDesc')}</label>
              <input
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs focus:border-zinc-400 focus:outline-none"
              />
            </div>
            <div>
              <label className="mb-1 block font-medium text-zinc-700">{t('knowledge.skillContent')}</label>
              <textarea
                required
                rows={6}
                value={content}
                onChange={(e) => setContent(e.target.value)}
                className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-2 font-mono text-xs leading-relaxed focus:border-zinc-400 focus:outline-none"
              />
            </div>
            <div className="flex items-center justify-between pt-1">
              <label className="inline-flex cursor-pointer items-center gap-2 text-zinc-700">
                <Switch checked={enabled} onCheckedChange={setEnabled} ariaLabel={t('knowledge.skillEnabled')} />
                {enabled ? t('knowledge.skillEnabled') : t('knowledge.skillDisabled')}
              </label>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setEditing(false)}
                  className="rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs text-zinc-600"
                >
                  {t('common.cancel')}
                </button>
                <button
                  type="submit"
                  disabled={saving || !slug.trim() || !name.trim() || !content.trim()}
                  className="cursor-pointer rounded-lg bg-[#0F172A] px-3.5 py-1.5 text-xs font-medium text-white transition-colors hover:bg-[#1E293B] disabled:opacity-40"
                >
                  {saving ? t('knowledge.saving') : t('knowledge.skillSave')}
                </button>
              </div>
            </div>
          </form>
        )}

        <div className="grid gap-4 sm:grid-cols-2">
          {skills.map((s) => (
            <div key={s.id} className="flex flex-col rounded-2xl border border-slate-200/80 bg-white p-5">
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <Sparkles className="h-4 w-4 shrink-0 text-[#2563EB]" />
                    <span className="truncate text-[13px] font-semibold text-[#0F172A]">{s.name}</span>
                  </div>
                  <div className="mt-1 flex items-center gap-1.5">
                    <span className="rounded bg-zinc-100 px-1.5 py-0.5 font-mono text-[10px] text-zinc-600">
                      {s.slug}
                    </span>
                    <span
                      className={
                        s.enabled
                          ? 'rounded bg-emerald-50 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700'
                          : 'rounded bg-zinc-100 px-1.5 py-0.5 text-[10px] text-zinc-400'
                      }
                    >
                      {s.enabled ? t('knowledge.skillEnabled') : t('knowledge.skillDisabled')}
                    </span>
                  </div>
                </div>
                {isAdmin && (
                  <div className="flex shrink-0 items-center gap-1">
                    <Switch
                      checked={s.enabled}
                      onCheckedChange={() => void handleToggle(s)}
                      ariaLabel={s.name}
                    />
                    <button
                      type="button"
                      onClick={() => openEdit(s)}
                      className="rounded p-1 text-zinc-400 hover:bg-zinc-100 hover:text-zinc-800"
                      title={t('knowledge.editSkill')}
                    >
                      <Pencil className="h-3.5 w-3.5" />
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleDelete(s)}
                      className="rounded p-1 text-zinc-400 hover:bg-rose-50 hover:text-rose-600"
                      title={t('common.delete')}
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                )}
              </div>
              {s.description && <p className="mt-2 text-xs leading-relaxed text-zinc-500">{s.description}</p>}
              <div className="mt-3 max-h-36 overflow-y-auto rounded-xl bg-zinc-50/90 p-3 text-[11px] leading-relaxed text-zinc-700">
                <MarkdownBody content={s.content} />
              </div>
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}

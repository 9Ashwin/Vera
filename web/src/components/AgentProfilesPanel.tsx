import { useCallback, useEffect, useState } from 'react'
import { Bot, Pencil, Plus, ShieldCheck, Trash2, X } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { Switch, TagsInput, cn } from '@vera/ui'
import type { AgentProfile, SkillGroup, ToolDescriptor } from '@/lib/types'

interface AgentProfilesPanelProps {
  token: string
  isAdmin: boolean
  onNotice: (msg: string) => void
  onError: (msg: string) => void
}

export function AgentProfilesPanel({ token, isAdmin, onNotice, onError }: AgentProfilesPanelProps) {
  const { t } = useI18n()
  const [profiles, setProfiles] = useState<AgentProfile[]>([])
  const [toolCatalog, setToolCatalog] = useState<ToolDescriptor[]>([])
  const [skillGroups, setSkillGroups] = useState<SkillGroup[]>([])
  const [editing, setEditing] = useState(false)
  const [saving, setSaving] = useState(false)

  // Editor form state
  const [slug, setSlug] = useState('')
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [skillGroupSlug, setSkillGroupSlug] = useState('general')
  const [systemPrompt, setSystemPrompt] = useState('')
  const [allowedTools, setAllowedTools] = useState<string[]>([
    'query_order',
    'query_shipping',
    'create_refund',
    'create_return',
    'escalate_to_human',
  ])
  const [handoffTriggers, setHandoffTriggers] = useState<string[]>([])
  const [maxTurns, setMaxTurns] = useState(12)
  const [isDefault, setIsDefault] = useState(false)
  const [enabled, setEnabled] = useState(true)

  const refresh = useCallback(async () => {
    if (!token) return
    try {
      const [res, groups] = await Promise.all([
        deskApi.listAgentProfiles(token),
        deskApi.listSkillGroups(token).catch(() => [] as SkillGroup[]),
      ])
      setProfiles(res.profiles ?? [])
      setToolCatalog(res.tool_catalog ?? [])
      setSkillGroups(groups)
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('settings.saveFailed'))
    }
  }, [token, onError, t])

  useEffect(() => {
    void refresh()
  }, [refresh])

  const openNew = () => {
    setSlug('')
    setName('')
    setDescription('')
    setSkillGroupSlug(skillGroups[0]?.slug ?? 'general')
    setSystemPrompt('')
    setAllowedTools(toolCatalog.map((tc) => tc.name))
    setHandoffTriggers([])
    setMaxTurns(10)
    setIsDefault(false)
    setEnabled(true)
    setEditing(true)
  }

  const openEdit = (p: AgentProfile) => {
    setSlug(p.slug)
    setName(p.name)
    setDescription(p.description)
    setSkillGroupSlug(p.skill_group_slug || 'general')
    setSystemPrompt(p.system_prompt)
    setAllowedTools(p.allowed_tools ?? [])
    setHandoffTriggers(p.handoff_triggers ?? [])
    setMaxTurns(p.max_turns_before_handoff || 12)
    setIsDefault(p.is_default)
    setEnabled(p.enabled)
    setEditing(true)
  }

  const toggleTool = (toolName: string) => {
    setAllowedTools((prev) =>
      prev.includes(toolName) ? prev.filter((item) => item !== toolName) : [...prev, toolName],
    )
  }

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!slug.trim() || !name.trim() || saving) return
    setSaving(true)
    try {
      const saved = await deskApi.upsertAgentProfile(token, {
        slug: slug.trim(),
        name: name.trim(),
        description: description.trim(),
        skill_group_slug: skillGroupSlug,
        system_prompt: systemPrompt.trim(),
        allowed_tools: allowedTools,
        kb_categories: [],
        skill_slugs: [],
        handoff_triggers: handoffTriggers,
        max_turns_before_handoff: maxTurns,
        is_default: isDefault,
        enabled,
      })
      setEditing(false)
      onNotice(t('agents.savedNotice', { name: saved.name }))
      await refresh()
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('settings.saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  const handleDelete = async (p: AgentProfile) => {
    if (!window.confirm(t('agents.deleteConfirm', { name: p.name }))) return
    try {
      await deskApi.deleteAgentProfile(token, p.id)
      onNotice(t('agents.deletedNotice'))
      await refresh()
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('settings.saveFailed'))
    }
  }

  const categoryBadge = (cat: string) => {
    if (cat === 'read_only') return { label: t('agents.toolReadOnly'), cls: 'bg-emerald-50 text-emerald-700' }
    if (cat === 'approval_guarded') return { label: t('agents.toolApproval'), cls: 'bg-amber-50 text-amber-700' }
    return { label: t('agents.toolHandoff'), cls: 'bg-[#EFF6FF] text-[#1D4ED8]' }
  }

  return (
    <section className="space-y-5 py-6">
      {/* Explicit Zero-Sandbox Architecture Boundary Banner */}
      <div className="flex items-start gap-3 rounded-xl border border-[#BFDBFE] bg-[#EFF6FF]/60 px-4 py-3 text-xs">
        <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-[#2563EB]" />
        <div>
          <div className="font-semibold text-[#0F172A]">{t('agents.boundaryTitle')}</div>
          <p className="mt-0.5 leading-relaxed text-[#475569]">{t('agents.boundaryDesc')}</p>
        </div>
      </div>

      {/* Action Bar */}
      {isAdmin && !editing && (
        <div className="flex justify-end">
          <button
            type="button"
            onClick={openNew}
            className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[#0F172A] px-3 py-1.5 text-xs font-medium text-white shadow-2xs transition-colors hover:bg-[#1E293B]"
          >
            <Plus className="h-3.5 w-3.5" />
            {t('agents.newProfile')}
          </button>
        </div>
      )}

      {/* Create / Edit Form */}
      {editing && (
        <form
          onSubmit={(e) => void handleSave(e)}
          className="space-y-4 rounded-2xl border border-zinc-200 bg-[#FAFAFA]/70 p-5 text-xs"
        >
          <div className="flex items-center justify-between">
            <h3 className="text-sm font-semibold text-zinc-900">
              {profiles.some((p) => p.slug === slug) ? t('agents.editProfile') : t('agents.newProfile')}
            </h3>
            <button
              type="button"
              onClick={() => setEditing(false)}
              className="rounded p-1 text-zinc-400 hover:bg-zinc-200/60 hover:text-zinc-700"
            >
              <X className="h-4 w-4" />
            </button>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block font-medium text-zinc-700">{t('agents.slug')}</label>
              <input
                required
                value={slug}
                onChange={(e) => setSlug(e.target.value)}
                placeholder={t('agents.slugPlaceholder')}
                className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-1.5 font-mono text-xs focus:border-zinc-400 focus:outline-none"
              />
            </div>
            <div>
              <label className="mb-1 block font-medium text-zinc-700">{t('agents.name')}</label>
              <input
                required
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={t('agents.namePlaceholder')}
                className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs focus:border-zinc-400 focus:outline-none"
              />
            </div>
          </div>

          <div>
            <label className="mb-1 block font-medium text-zinc-700">{t('agents.description')}</label>
            <input
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder={t('agents.descriptionPlaceholder')}
              className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs focus:border-zinc-400 focus:outline-none"
            />
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block font-medium text-zinc-700">{t('agents.skillGroup')}</label>
              <select
                value={skillGroupSlug}
                onChange={(e) => setSkillGroupSlug(e.target.value)}
                className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs focus:border-zinc-400 focus:outline-none"
              >
                {skillGroups.length > 0 ? (
                  skillGroups.map((sg) => (
                    <option key={sg.slug} value={sg.slug}>
                      {sg.name} ({sg.slug})
                    </option>
                  ))
                ) : (
                  <>
                    <option value="general">general</option>
                    <option value="after_sales">after_sales</option>
                    <option value="vip">vip</option>
                  </>
                )}
              </select>
            </div>
            <div>
              <label className="mb-1 block font-medium text-zinc-700">{t('agents.maxTurns')}</label>
              <input
                type="number"
                min={1}
                max={30}
                value={maxTurns}
                onChange={(e) => setMaxTurns(Number(e.target.value) || 10)}
                className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs tabular-nums focus:border-zinc-400 focus:outline-none"
              />
            </div>
          </div>

          <div>
            <label className="mb-1.5 block font-medium text-zinc-700">{t('agents.allowedTools')}</label>
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
              {toolCatalog.map((tool) => {
                const checked = allowedTools.includes(tool.name)
                const badge = categoryBadge(tool.category)
                return (
                  <label
                    key={tool.name}
                    className={cn(
                      'flex cursor-pointer items-start gap-2.5 rounded-xl border bg-white p-2.5 transition-colors',
                      checked ? 'border-zinc-900/60 bg-zinc-50/60' : 'border-zinc-200/80 opacity-70',
                    )}
                  >
                    <input
                      type="checkbox"
                      checked={checked}
                      onChange={() => toggleTool(tool.name)}
                      className="mt-0.5 rounded border-zinc-300"
                    />
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-1.5">
                        <span className="font-mono font-semibold text-zinc-900">{tool.name}</span>
                        <span className={cn('rounded px-1.5 py-0.5 text-[10px] font-medium', badge.cls)}>
                          {badge.label}
                        </span>
                      </div>
                      <div className="mt-0.5 text-[11px] text-zinc-500">{tool.description}</div>
                    </div>
                  </label>
                )
              })}
            </div>
          </div>

          <div>
            <label className="mb-1 block font-medium text-zinc-700">{t('agents.handoffTriggers')}</label>
            <TagsInput
              value={handoffTriggers}
              onChange={setHandoffTriggers}
              placeholder={t('agents.handoffTriggersPlaceholder')}
            />
          </div>

          <div>
            <label className="mb-1 block font-medium text-zinc-700">{t('agents.systemPrompt')}</label>
            <textarea
              rows={3}
              value={systemPrompt}
              onChange={(e) => setSystemPrompt(e.target.value)}
              placeholder={t('agents.systemPromptPlaceholder')}
              className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-2 text-xs leading-relaxed focus:border-zinc-400 focus:outline-none"
            />
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
            <div className="flex items-center gap-5">
              <label className="inline-flex cursor-pointer items-center gap-2 text-zinc-700">
                <Switch checked={enabled} onCheckedChange={setEnabled} ariaLabel={t('agents.enabled')} />
                {t('agents.enabled')}
              </label>
              <label className="inline-flex cursor-pointer items-center gap-2 text-zinc-700">
                <input
                  type="checkbox"
                  checked={isDefault}
                  onChange={(e) => setIsDefault(e.target.checked)}
                  className="rounded border-zinc-300"
                />
                {t('agents.isDefault')}
              </label>
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => setEditing(false)}
                className="rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs font-medium text-zinc-600 hover:bg-zinc-50"
              >
                {t('common.cancel')}
              </button>
              <button
                type="submit"
                disabled={saving || !slug.trim() || !name.trim()}
                className="cursor-pointer rounded-lg bg-[#0F172A] px-3.5 py-1.5 text-xs font-medium text-white transition-colors hover:bg-[#1E293B] disabled:opacity-40"
              >
                {saving ? t('settings.saving') : t('agents.saveProfile')}
              </button>
            </div>
          </div>
        </form>
      )}

      {/* Profile List */}
      <div className="divide-y divide-slate-200/80 rounded-2xl border border-slate-200/80 bg-white">
        {profiles.map((p) => (
          <div key={p.id} className="flex items-start justify-between gap-4 p-4">
            <div className="min-w-0 flex-1 space-y-1.5">
              <div className="flex flex-wrap items-center gap-2">
                <Bot className="h-4 w-4 text-[#2563EB]" />
                <span className="text-sm font-semibold text-[#0F172A]">{p.name}</span>
                <span className="rounded bg-[#F1F5F9] px-1.5 py-0.5 font-mono text-[11px] text-[#475569]">
                  {p.slug}
                </span>
                {p.skill_group_slug && (
                  <span className="rounded bg-[#EFF6FF] px-1.5 py-0.5 text-[11px] font-medium text-[#1D4ED8]">
                    {p.skill_group_slug}
                  </span>
                )}
                {p.is_default && (
                  <span className="rounded bg-emerald-50 px-1.5 py-0.5 text-[10px] font-semibold text-emerald-700">
                    {t('agents.defaultBadge')}
                  </span>
                )}
                {!p.enabled && (
                  <span className="rounded bg-zinc-100 px-1.5 py-0.5 text-[10px] text-zinc-400">
                    {t('agents.disabledBadge')}
                  </span>
                )}
              </div>
              {p.description && <p className="text-xs leading-relaxed text-zinc-600">{p.description}</p>}
              <div className="flex flex-wrap items-center gap-2 pt-0.5 text-[11px] text-zinc-500">
                <span className="rounded-md bg-zinc-50 px-2 py-0.5 ring-1 ring-zinc-200/70">
                  {t('agents.toolsCount', { count: p.allowed_tools.length })}
                </span>
                <span className="rounded-md bg-zinc-50 px-2 py-0.5 ring-1 ring-zinc-200/70">
                  {t('agents.turnsBadge', { count: p.max_turns_before_handoff })}
                </span>
                {p.handoff_triggers.length > 0 && (
                  <span className="rounded-md bg-amber-50/70 px-2 py-0.5 text-amber-800 ring-1 ring-amber-200/60">
                    {t('agents.triggersCount', { count: p.handoff_triggers.length })}:{' '}
                    {p.handoff_triggers.slice(0, 3).join(', ')}
                  </span>
                )}
              </div>
            </div>
            {isAdmin && (
              <div className="flex shrink-0 items-center gap-1">
                <button
                  type="button"
                  onClick={() => openEdit(p)}
                  className="rounded-lg p-1.5 text-zinc-400 hover:bg-zinc-100 hover:text-zinc-800"
                  title={t('agents.editProfile')}
                >
                  <Pencil className="h-3.5 w-3.5" />
                </button>
                {!p.is_default && (
                  <button
                    type="button"
                    onClick={() => void handleDelete(p)}
                    className="rounded-lg p-1.5 text-zinc-400 hover:bg-rose-50 hover:text-rose-600"
                    title={t('common.delete')}
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                )}
              </div>
            )}
          </div>
        ))}
      </div>
    </section>
  )
}

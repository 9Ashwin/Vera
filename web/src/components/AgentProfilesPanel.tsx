import { useCallback, useEffect, useState } from 'react'
import { Bot, Pencil, Plus, ShieldCheck, Trash2, X } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { formatSkillGroupLabel, formatToolLabel } from '@/lib/labels'
import { Switch, TagsInput, cn } from '@vera/ui'
import type { AgentProfile, SkillGroup, ToolDescriptor, WorkspaceSkill } from '@/lib/types'

interface AgentProfilesPanelProps {
  token: string
  isAdmin: boolean
  onNotice: (msg: string) => void
  onError: (msg: string) => void
}

export function AgentProfilesPanel({ token, isAdmin, onNotice, onError }: AgentProfilesPanelProps) {
  const { locale, t } = useI18n()
  const [profiles, setProfiles] = useState<AgentProfile[]>([])
  const [toolCatalog, setToolCatalog] = useState<ToolDescriptor[]>([])
  const [skillGroups, setSkillGroups] = useState<SkillGroup[]>([])
  const [workspaceSkills, setWorkspaceSkills] = useState<WorkspaceSkill[]>([])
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
  const [skillSlugs, setSkillSlugs] = useState<string[]>([])
  const [handoffTriggers, setHandoffTriggers] = useState<string[]>([])
  const [maxTurns, setMaxTurns] = useState(12)
  const [isDefault, setIsDefault] = useState(false)
  const [enabled, setEnabled] = useState(true)

  const refresh = useCallback(async () => {
    if (!token) return
    try {
      const [res, groups, wsSkills] = await Promise.all([
        deskApi.listAgentProfiles(token),
        deskApi.listSkillGroups(token).catch(() => [] as SkillGroup[]),
        deskApi.listWorkspaceSkills(token).catch(() => [] as WorkspaceSkill[]),
      ])
      setProfiles(res.profiles ?? [])
      setToolCatalog(res.tool_catalog ?? [])
      setSkillGroups(groups)
      setWorkspaceSkills(wsSkills.filter((sk) => sk.enabled))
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
    setSkillSlugs([])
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
    setSkillSlugs(p.skill_slugs ?? [])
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

  const toggleSkill = (slugVal: string) => {
    setSkillSlugs((prev) =>
      prev.includes(slugVal) ? prev.filter((item) => item !== slugVal) : [...prev, slugVal],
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
        skill_slugs: skillSlugs,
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
    if (cat === 'read_only') return { label: t('agents.toolReadOnly'), cls: 'bg-[var(--success-surface)] text-[var(--success-foreground)]' }
    if (cat === 'approval_guarded') return { label: t('agents.toolApproval'), cls: 'bg-[var(--warning-surface)] text-[var(--warning-foreground)]' }
    return { label: t('agents.toolHandoff'), cls: 'bg-[var(--primary)]/10 text-[var(--primary)]' }
  }

  return (
    <section className="space-y-5 py-6">
      {/* Explicit Zero-Sandbox Architecture Boundary Banner */}
      <div className="flex items-start gap-3 rounded-xl border border-[var(--primary)]/25 bg-[var(--primary)]/10 px-4 py-3 text-xs">
        <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-[var(--primary)]" />
        <div>
          <div className="font-semibold text-[var(--foreground)]">{t('agents.boundaryTitle')}</div>
          <p className="mt-0.5 leading-relaxed text-[var(--muted-foreground)]">{t('agents.boundaryDesc')}</p>
        </div>
      </div>

      {/* Action Bar */}
      {isAdmin && !editing && (
        <div className="flex justify-end">
          <button
            type="button"
            onClick={openNew}
            className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--btn-primary)] px-3 py-1.5 text-xs font-medium text-[var(--btn-primary-foreground)] shadow-2xs transition-colors hover:bg-[var(--btn-primary-hover)]"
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
          className="space-y-4 rounded-2xl border border-[var(--border)] bg-[var(--secondary)]/60 p-5 text-xs"
        >
          <div className="flex items-center justify-between">
            <h3 className="text-sm font-semibold text-[var(--foreground)]">
              {profiles.some((p) => p.slug === slug) ? t('agents.editProfile') : t('agents.newProfile')}
            </h3>
            <button
              type="button"
              onClick={() => setEditing(false)}
              className="rounded p-1 text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]/85"
            >
              <X className="h-4 w-4" />
            </button>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('agents.slug')}</label>
              <input
                required
                value={slug}
                onChange={(e) => setSlug(e.target.value)}
                placeholder={t('agents.slugPlaceholder')}
                className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 font-mono text-xs focus:border-[var(--ring)] focus:outline-none"
              />
            </div>
            <div>
              <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('agents.name')}</label>
              <input
                required
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={t('agents.namePlaceholder')}
                className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs focus:border-[var(--ring)] focus:outline-none"
              />
            </div>
          </div>

          <div>
            <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('agents.description')}</label>
            <input
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder={t('agents.descriptionPlaceholder')}
              className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs focus:border-[var(--ring)] focus:outline-none"
            />
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('agents.skillGroup')}</label>
              <select
                value={skillGroupSlug}
                onChange={(e) => setSkillGroupSlug(e.target.value)}
                className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs focus:border-[var(--ring)] focus:outline-none"
              >
                {skillGroups.length > 0 ? (
                  skillGroups.map((sg) => (
                    <option key={sg.slug} value={sg.slug}>
                      {sg.name} ({sg.slug})
                    </option>
                  ))
                ) : (
                  <>
                    <option value="general">{formatSkillGroupLabel('general', locale)}</option>
                    <option value="after_sales">{formatSkillGroupLabel('after_sales', locale)}</option>
                    <option value="vip">{formatSkillGroupLabel('vip', locale)}</option>
                  </>
                )}
              </select>
            </div>
            <div>
              <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('agents.maxTurns')}</label>
              <input
                type="number"
                min={1}
                max={30}
                value={maxTurns}
                onChange={(e) => setMaxTurns(Number(e.target.value) || 10)}
                className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs tabular-nums focus:border-[var(--ring)] focus:outline-none"
              />
            </div>
          </div>

          <div>
            <label className="mb-1.5 block font-medium text-[var(--foreground)]/85">{t('agents.allowedTools')}</label>
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
              {toolCatalog.map((tool) => {
                const checked = allowedTools.includes(tool.name)
                const badge = categoryBadge(tool.category)
                return (
                  <label
                    key={tool.name}
                    className={cn(
                      'flex cursor-pointer items-start gap-2.5 rounded-xl border bg-[var(--card)] p-2.5 transition-colors',
                      checked ? 'border-[var(--primary)]/60 bg-[var(--secondary)]/60' : 'border-[var(--border)] opacity-70',
                    )}
                  >
                    <input
                      type="checkbox"
                      checked={checked}
                      onChange={() => toggleTool(tool.name)}
                      className="mt-0.5 rounded border-[var(--input)]"
                    />
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-1.5">
                        <span className="font-semibold text-[var(--foreground)]">{formatToolLabel(tool.name, locale)}</span>
                        <span className={cn('rounded px-1.5 py-0.5 text-[10px] font-medium', badge.cls)}>
                          {badge.label}
                        </span>
                      </div>
                      <div className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">{tool.description}</div>
                    </div>
                  </label>
                )
              })}
            </div>
          </div>

          {workspaceSkills.length > 0 && (
            <div>
              <div className="mb-1 flex flex-wrap items-baseline justify-between gap-2">
                <label className="font-medium text-[var(--foreground)]/85">{t('agents.skills')}</label>
                <span className="text-[11px] text-[var(--muted-foreground)]">{t('agents.skillsHint')}</span>
              </div>
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                {workspaceSkills.map((sk) => {
                  const checked = skillSlugs.includes(sk.slug)
                  return (
                    <label
                      key={sk.id}
                      className={cn(
                        'flex cursor-pointer items-start gap-2 rounded-xl border bg-[var(--card)] p-2.5 transition-colors',
                        checked ? 'border-[var(--primary)]/60 bg-[var(--secondary)]/60' : 'border-[var(--border)] opacity-80',
                      )}
                    >
                      <input
                        type="checkbox"
                        checked={checked}
                        onChange={() => toggleSkill(sk.slug)}
                        className="mt-0.5 rounded border-[var(--input)]"
                      />
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-1.5">
                          <span className="font-semibold text-[var(--foreground)]">{sk.name}</span>
                          <span className="rounded bg-[var(--accent)] px-1.5 py-0.5 font-mono text-[10px] text-[var(--muted-foreground)]">
                            {sk.slug}
                          </span>
                        </div>
                        {sk.description && (
                          <div className="mt-0.5 line-clamp-2 text-[11px] text-[var(--muted-foreground)]">
                            {sk.description}
                          </div>
                        )}
                      </div>
                    </label>
                  )
                })}
              </div>
            </div>
          )}

          <div>
            <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('agents.handoffTriggers')}</label>
            <TagsInput
              value={handoffTriggers}
              onChange={setHandoffTriggers}
              placeholder={t('agents.handoffTriggersPlaceholder')}
            />
          </div>

          <div>
            <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('agents.systemPrompt')}</label>
            <textarea
              rows={3}
              value={systemPrompt}
              onChange={(e) => setSystemPrompt(e.target.value)}
              placeholder={t('agents.systemPromptPlaceholder')}
              className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs leading-relaxed focus:border-[var(--ring)] focus:outline-none"
            />
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
            <div className="flex flex-wrap items-center gap-5">
              <label className="inline-flex cursor-pointer items-center gap-2 text-[var(--foreground)]/85">
                <Switch checked={enabled} onCheckedChange={setEnabled} ariaLabel={t('agents.enabled')} />
                {t('agents.enabled')}
              </label>
              <label className="inline-flex cursor-pointer items-center gap-2 text-[var(--foreground)]/85">
                <input
                  type="checkbox"
                  checked={isDefault}
                  onChange={(e) => setIsDefault(e.target.checked)}
                  className="rounded border-[var(--input)]"
                />
                {t('agents.isDefault')}
              </label>
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => setEditing(false)}
                className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs font-medium text-[var(--muted-foreground)] hover:bg-[var(--secondary)]"
              >
                {t('common.cancel')}
              </button>
              <button
                type="submit"
                disabled={saving || !slug.trim() || !name.trim()}
                className="cursor-pointer rounded-lg bg-[var(--btn-primary)] px-3.5 py-1.5 text-xs font-medium text-[var(--btn-primary-foreground)] transition-colors hover:bg-[var(--btn-primary-hover)] disabled:opacity-40"
              >
                {saving ? t('settings.saving') : t('agents.saveProfile')}
              </button>
            </div>
          </div>
        </form>
      )}

      {/* Profile List */}
      <div className="divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)] bg-[var(--card)]">
        {profiles.map((p) => (
          <div key={p.id} className="flex items-start justify-between gap-4 p-4">
            <div className="min-w-0 flex-1 space-y-1.5">
              <div className="flex flex-wrap items-center gap-2">
                <Bot className="h-4 w-4 text-[var(--primary)]" />
                <span className="text-sm font-semibold text-[var(--foreground)]">{p.name}</span>
                <span className="rounded bg-[var(--accent)] px-1.5 py-0.5 font-mono text-[11px] text-[var(--muted-foreground)]">
                  {p.slug}
                </span>
                {p.skill_group_slug && (
                  <span className="rounded bg-[var(--primary)]/10 px-1.5 py-0.5 text-[11px] font-medium text-[var(--primary)]">
                    {formatSkillGroupLabel(p.skill_group_slug, locale)}
                  </span>
                )}
                {p.is_default && (
                  <span className="rounded bg-[var(--success-surface)] px-1.5 py-0.5 text-[10px] font-semibold text-[var(--success-foreground)]">
                    {t('agents.defaultBadge')}
                  </span>
                )}
                {!p.enabled && (
                  <span className="rounded bg-[var(--accent)] px-1.5 py-0.5 text-[10px] text-[var(--muted-foreground)]">
                    {t('agents.disabledBadge')}
                  </span>
                )}
              </div>
              {p.description && <p className="text-xs leading-relaxed text-[var(--muted-foreground)]">{p.description}</p>}
              <div className="flex flex-wrap items-center gap-2 pt-0.5 text-[11px] text-[var(--muted-foreground)]">
                <span className="rounded-md bg-[var(--secondary)] px-2 py-0.5 ring-1 ring-[var(--border)]">
                  {t('agents.toolsCount', { count: p.allowed_tools.length })}
                </span>
                <span className="rounded-md bg-[var(--secondary)] px-2 py-0.5 ring-1 ring-[var(--border)]">
                  {t('agents.turnsBadge', { count: p.max_turns_before_handoff })}
                </span>
                {(p.skill_slugs ?? []).length > 0 && (
                  <span className="rounded-md bg-[var(--secondary)] px-2 py-0.5 ring-1 ring-[var(--border)]">
                    {t('agents.skillsCount', { count: p.skill_slugs.length })}
                  </span>
                )}
                {p.handoff_triggers.length > 0 && (
                  <span className="rounded-md bg-[var(--warning-surface)] px-2 py-0.5 text-[var(--warning-foreground)]">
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
                  className="rounded-lg p-1.5 text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                  title={t('agents.editProfile')}
                >
                  <Pencil className="h-3.5 w-3.5" />
                </button>
                {!p.is_default && (
                  <button
                    type="button"
                    onClick={() => void handleDelete(p)}
                    className="rounded-lg p-1.5 text-[var(--muted-foreground)] hover:bg-[var(--error-surface)] hover:text-[var(--error-foreground)]"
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

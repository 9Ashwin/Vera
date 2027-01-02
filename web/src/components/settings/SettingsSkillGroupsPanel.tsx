import { useState } from 'react'
import { Save, Sliders } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type { SkillGroup } from '@/lib/types'

interface SettingsSkillGroupsPanelProps {
  token: string
  isAdmin: boolean
  skillGroups: SkillGroup[]
  onRefresh: () => Promise<void>
  onNotice: (msg: string | null) => void
}

export function SettingsSkillGroupsPanel({
  token,
  isAdmin,
  skillGroups,
  onRefresh,
  onNotice,
}: SettingsSkillGroupsPanelProps) {
  const { t } = useI18n()
  const [editingSgSlug, setEditingSgSlug] = useState<string | null>(null)
  const [sgDraft, setSgDraft] = useState<{
    name: string
    description: string
    priority_weight: number
    keywords: string
    default_wecom_userid: string
    default_feishu_open_id: string
  }>({
    name: '',
    description: '',
    priority_weight: 10,
    keywords: '',
    default_wecom_userid: '',
    default_feishu_open_id: '',
  })
  const [savingSg, setSavingSg] = useState(false)

  const openSkillGroupEditor = (sg: SkillGroup) => {
    if (editingSgSlug === sg.slug) {
      setEditingSgSlug(null)
      return
    }
    setSgDraft({
      name: sg.name,
      description: sg.description,
      priority_weight: sg.priority_weight,
      keywords: (sg.auto_route_keywords ?? []).join(', '),
      default_wecom_userid: sg.default_wecom_userid ?? '',
      default_feishu_open_id: sg.default_feishu_open_id ?? '',
    })
    setEditingSgSlug(sg.slug)
  }

  const handleSaveSkillGroup = async (slug: string) => {
    if (!token || savingSg) return
    setSavingSg(true)
    try {
      const kws = sgDraft.keywords
        .split(/[,，\n]/)
        .map((s) => s.trim())
        .filter(Boolean)
      await deskApi.upsertSkillGroup(token, slug, {
        name: sgDraft.name.trim() || slug,
        description: sgDraft.description.trim(),
        priority_weight: Number(sgDraft.priority_weight) || 10,
        auto_route_keywords: kws,
        default_wecom_userid: sgDraft.default_wecom_userid.trim(),
        default_feishu_open_id: sgDraft.default_feishu_open_id.trim(),
      })
      setEditingSgSlug(null)
      onNotice(t('settings.sgSavedNotice'))
      await onRefresh()
    } finally {
      setSavingSg(false)
    }
  }

  return (
    <section className="py-6">
      <h2 className="text-sm font-semibold text-[var(--foreground)]">{t('settings.sgTitle')}</h2>
      <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{t('settings.sgDesc')}</p>

      <div className="mt-4 divide-y divide-[var(--border)] rounded-xl border border-[var(--border)]">
        {skillGroups.map((sg) => {
          const isEditing = editingSgSlug === sg.slug
          return (
            <div key={sg.slug} className="p-3.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="rounded-md bg-[var(--secondary)] px-2 py-0.5 font-mono text-[11px] font-medium text-[var(--foreground)]">
                    {sg.slug}
                  </span>
                  <span className="text-xs font-semibold text-[var(--foreground)]">{sg.name}</span>
                  <span className="text-[11px] text-[var(--muted-foreground)]">
                    {t('settings.sgPriority')}: {sg.priority_weight}
                  </span>
                </div>
                {isAdmin && (
                  <button
                    type="button"
                    onClick={() => openSkillGroupEditor(sg)}
                    className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1 text-[11px] font-medium text-[var(--foreground)] hover:bg-[var(--accent)]"
                  >
                    <Sliders className="h-3 w-3" />
                    {t('settings.sgEditBtn')}
                  </button>
                )}
              </div>
              <div className="mt-1.5 flex flex-wrap items-center gap-3 text-[11px] text-[var(--muted-foreground)]">
                {(sg.auto_route_keywords ?? []).length > 0 && (
                  <span>{(sg.auto_route_keywords ?? []).join(', ')}</span>
                )}
                {sg.default_wecom_userid && <span>WeCom: {sg.default_wecom_userid}</span>}
                {sg.default_feishu_open_id && <span>Feishu: {sg.default_feishu_open_id}</span>}
              </div>
              {isEditing && (
                <div className="mt-3 space-y-2.5 rounded-xl border border-[var(--border)] bg-[var(--secondary)]/60 p-3">
                  <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
                    <input
                      value={sgDraft.name}
                      onChange={(e) => setSgDraft((p) => ({ ...p, name: e.target.value }))}
                      className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                    />
                    <input
                      type="number"
                      value={sgDraft.priority_weight}
                      onChange={(e) =>
                        setSgDraft((p) => ({ ...p, priority_weight: Number(e.target.value) || 0 }))
                      }
                      placeholder={t('settings.sgPriority')}
                      className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                    />
                    <input
                      value={sgDraft.keywords}
                      onChange={(e) => setSgDraft((p) => ({ ...p, keywords: e.target.value }))}
                      placeholder={t('settings.sgKeywordsPlaceholder')}
                      className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                    />
                  </div>
                  <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                    <input
                      value={sgDraft.default_wecom_userid}
                      onChange={(e) =>
                        setSgDraft((p) => ({ ...p, default_wecom_userid: e.target.value }))
                      }
                      placeholder={t('settings.sgDefaultWecom')}
                      className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                    />
                    <input
                      value={sgDraft.default_feishu_open_id}
                      onChange={(e) =>
                        setSgDraft((p) => ({ ...p, default_feishu_open_id: e.target.value }))
                      }
                      placeholder={t('settings.sgDefaultFeishu')}
                      className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                    />
                  </div>
                  <div className="flex justify-end gap-2">
                    <button
                      type="button"
                      onClick={() => setEditingSgSlug(null)}
                      className="cursor-pointer rounded-lg border border-[var(--border)] px-3 py-1.5 text-xs text-[var(--muted-foreground)] hover:bg-[var(--card)]"
                    >
                      {t('common.cancel')}
                    </button>
                    <button
                      type="button"
                      disabled={savingSg}
                      onClick={() => void handleSaveSkillGroup(sg.slug)}
                      className="inline-flex cursor-pointer items-center gap-1 rounded-lg bg-[var(--btn-primary)] px-3 py-1.5 text-xs font-medium text-[var(--btn-primary-foreground)] hover:bg-[var(--btn-primary-hover)] disabled:opacity-40"
                    >
                      <Save className="h-3 w-3" />
                      {t('settings.sgSaveBtn')}
                    </button>
                  </div>
                </div>
              )}
            </div>
          )
        })}
      </div>
    </section>
  )
}

import { useI18n } from '@/i18n'
import { BUILTIN_LINKABLE_TOOLS, parseTagList } from '@/lib/knowledgeGovernance'
import { cn } from '@/components/ui'

interface KnowledgeGovernanceFieldsProps {
  entityAliases: string
  onChangeEntityAliases: (v: string) => void
  applicableScope: string
  onChangeApplicableScope: (v: string) => void
  ownerName: string
  onChangeOwnerName: (v: string) => void
  linkedTools: string
  onChangeLinkedTools: (v: string) => void
  versionNo?: number
  isEditingExisting?: boolean
}

export function KnowledgeGovernanceFields({
  entityAliases,
  onChangeEntityAliases,
  applicableScope,
  onChangeApplicableScope,
  ownerName,
  onChangeOwnerName,
  linkedTools,
  onChangeLinkedTools,
  versionNo,
  isEditingExisting,
}: KnowledgeGovernanceFieldsProps) {
  const { t } = useI18n()
  const activeTools = parseTagList(linkedTools)

  const toggleToolChip = (toolName: string) => {
    const has = activeTools.some((item) => item.toLowerCase() === toolName.toLowerCase())
    const next = has
      ? activeTools.filter((item) => item.toLowerCase() !== toolName.toLowerCase())
      : [...activeTools, toolName]
    onChangeLinkedTools(next.join(', '))
  }

  return (
    <>
      <div className="col-span-6">
        <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
          {t('knowledge.aliasesLabel')}
        </label>
        <input
          value={entityAliases}
          onChange={(e) => onChangeEntityAliases(e.target.value)}
          placeholder={t('knowledge.aliasesPlaceholder')}
          className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
        />
      </div>

      <div className="col-span-4">
        <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
          {t('knowledge.scopeLabel')}
        </label>
        <input
          value={applicableScope}
          onChange={(e) => onChangeApplicableScope(e.target.value)}
          placeholder={t('knowledge.scopePlaceholder')}
          className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
        />
      </div>

      <div className="col-span-2">
        <div className="mb-1 flex items-center justify-between gap-1">
          <label className="block text-[11px] font-medium text-[var(--muted-foreground)]">
            {t('knowledge.ownerLabel')}
          </label>
          {isEditingExisting && (
            <span className="rounded bg-[var(--accent)] px-1.5 py-0.5 font-mono text-[10px] font-semibold text-[var(--foreground)] tabular-nums">
              v{versionNo ?? 1}
            </span>
          )}
        </div>
        <input
          value={ownerName}
          onChange={(e) => onChangeOwnerName(e.target.value)}
          placeholder={t('knowledge.ownerPlaceholder')}
          className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
        />
      </div>

      <div className="col-span-12">
        <div className="mb-1 flex flex-wrap items-center justify-between gap-2">
          <label className="text-[11px] font-medium text-[var(--muted-foreground)]">
            {t('knowledge.linkedToolsLabel')}
          </label>
          <div className="flex flex-wrap gap-1">
            {BUILTIN_LINKABLE_TOOLS.map((toolName) => {
              const selected = activeTools.some((item) => item.toLowerCase() === toolName)
              return (
                <button
                  key={toolName}
                  type="button"
                  onClick={() => toggleToolChip(toolName)}
                  className={cn(
                    'cursor-pointer rounded-md border px-1.5 py-0.5 font-mono text-[10px] transition-colors',
                    selected
                      ? 'border-[var(--primary)]/35 bg-[var(--primary)]/12 font-semibold text-[var(--primary)]'
                      : 'border-[var(--border)] bg-[var(--card)] text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                  )}
                >
                  {selected ? '✓ ' : '+ '}
                  {toolName}
                </button>
              )
            })}
          </div>
        </div>
        <input
          value={linkedTools}
          onChange={(e) => onChangeLinkedTools(e.target.value)}
          placeholder={t('knowledge.linkedToolsPlaceholder')}
          className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-1.5 font-mono text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
        />
      </div>
    </>
  )
}

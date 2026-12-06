import { Loader2, X } from 'lucide-react'
import { useI18n } from '@/i18n'
import type { EvalMemoryMode } from '@/lib/evalMemoryAblation'

interface RunEvalModalProps {
  open: boolean
  candName: string
  promptOverride: string
  memoryMode: EvalMemoryMode
  trialsCount: number
  judgeEnabled: boolean
  running: boolean
  onClose: () => void
  onCandNameChange: (v: string) => void
  onPromptOverrideChange: (v: string) => void
  onMemoryModeChange: (v: EvalMemoryMode) => void
  onTrialsCountChange: (v: number) => void
  onJudgeEnabledChange: (v: boolean) => void
  onSubmit: () => void
}

export function RunEvalModal({
  open,
  candName,
  promptOverride,
  memoryMode,
  trialsCount,
  judgeEnabled,
  running,
  onClose,
  onCandNameChange,
  onPromptOverrideChange,
  onMemoryModeChange,
  onTrialsCountChange,
  onJudgeEnabledChange,
  onSubmit,
}: RunEvalModalProps) {
  const { t } = useI18n()
  if (!open) return null

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4">
      <div className="w-full max-w-md rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5 shadow-xl">
        <div className="flex items-center justify-between">
          <h3 className="text-sm font-semibold text-[var(--foreground)]">{t('evals.runModalTitle')}</h3>
          <button type="button" onClick={onClose} className="rounded p-1 text-[var(--muted-foreground)]">
            <X className="h-4 w-4" />
          </button>
        </div>
        <div className="mt-4 space-y-3 text-xs">
          <div>
            <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('evals.candNameLabel')}</label>
            <input
              value={candName}
              onChange={(e) => onCandNameChange(e.target.value)}
              placeholder={t('evals.candNamePlaceholder')}
              className="w-full rounded-lg border border-[var(--input)] px-3 py-2 text-sm"
            />
          </div>
          <div>
            <label className="mb-1 block font-medium text-[var(--foreground)]/85">
              {t('evals.promptOverrideLabel')}
            </label>
            <textarea
              rows={3}
              value={promptOverride}
              onChange={(e) => onPromptOverrideChange(e.target.value)}
              placeholder={t('evals.promptOverridePlaceholder')}
              className="w-full rounded-lg border border-[var(--input)] px-3 py-2 text-xs"
            />
          </div>
          <details className="rounded-lg border border-[var(--border)] bg-[var(--secondary)]/50 px-3 py-2">
            <summary className="cursor-pointer select-none text-xs font-medium text-[var(--muted-foreground)]">
              {t('evals.advancedRunOptions')}
            </summary>
            <div className="mt-3 space-y-3">
              <div>
                <label className="mb-1 block font-medium text-[var(--foreground)]/85">
                  {t('evals.memoryModeLabel')}
                </label>
                <select
                  value={memoryMode}
                  onChange={(e) => onMemoryModeChange(e.target.value as EvalMemoryMode)}
                  className="w-full rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 py-1.5 text-xs"
                >
                  <option value="default">{t('evals.memoryModeDefault')}</option>
                  <option value="on">{t('evals.memoryModeOn')}</option>
                  <option value="off">{t('evals.memoryModeOff')}</option>
                </select>
              </div>
              <div>
                <label className="mb-1 block font-medium text-[var(--foreground)]/85">
                  {t('evals.trialsLabel')}
                </label>
                <select
                  value={trialsCount}
                  onChange={(e) => onTrialsCountChange(Number(e.target.value) || 1)}
                  className="w-full rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 py-1.5 text-xs"
                >
                  <option value={1}>{t('evals.trialsOption', { count: 1 })}</option>
                  <option value={3}>{t('evals.trialsOption', { count: 3 })}</option>
                </select>
              </div>
              <label className="flex items-center gap-2 text-[var(--foreground)]/85">
                <input
                  type="checkbox"
                  checked={judgeEnabled}
                  onChange={(e) => onJudgeEnabledChange(e.target.checked)}
                />
                {t('evals.enableJudge')}
              </label>
            </div>
          </details>
        </div>
        <div className="mt-4 flex justify-end gap-2">
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg border border-[var(--input)] px-3.5 py-1.5 text-xs font-medium text-[var(--foreground)]/85"
          >
            {t('common.cancel')}
          </button>
          <button
            type="button"
            disabled={running}
            onClick={onSubmit}
            className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--primary)] px-4 py-1.5 text-xs font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105 disabled:opacity-50"
          >
            {running && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
            {running ? t('evals.runningBtn') : t('evals.startRunBtn')}
          </button>
        </div>
      </div>
    </div>
  )
}

interface AddEvalCaseModalProps {
  open: boolean
  categoryOptions: Array<{ value: string; label: string }>
  newCaseKey: string
  newCategory: string
  newInput: string
  newRef: string
  newMustContain: string
  newMustNotContain: string
  newCritical: boolean
  onClose: () => void
  onCaseKeyChange: (v: string) => void
  onCategoryChange: (v: string) => void
  onInputChange: (v: string) => void
  onRefChange: (v: string) => void
  onMustContainChange: (v: string) => void
  onMustNotContainChange: (v: string) => void
  onCriticalChange: (v: boolean) => void
  onSubmit: () => void
}

export function AddEvalCaseModal({
  open,
  categoryOptions,
  newCaseKey,
  newCategory,
  newInput,
  newRef,
  newMustContain,
  newMustNotContain,
  newCritical,
  onClose,
  onCaseKeyChange,
  onCategoryChange,
  onInputChange,
  onRefChange,
  onMustContainChange,
  onMustNotContainChange,
  onCriticalChange,
  onSubmit,
}: AddEvalCaseModalProps) {
  const { t } = useI18n()
  if (!open) return null

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4">
      <div className="w-full max-w-md rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5 shadow-xl">
        <div className="flex items-center justify-between">
          <h3 className="text-sm font-semibold text-[var(--foreground)]">{t('evals.caseModalTitle')}</h3>
          <button type="button" onClick={onClose} className="rounded p-1 text-[var(--muted-foreground)]">
            <X className="h-4 w-4" />
          </button>
        </div>
        <div className="mt-4 space-y-2.5 text-xs">
          <div className="grid grid-cols-2 gap-2.5">
            <div>
              <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('evals.caseKeyLabel')}</label>
              <input
                value={newCaseKey}
                onChange={(e) => onCaseKeyChange(e.target.value)}
                placeholder="invoice-reissue"
                className="w-full rounded-lg border border-[var(--input)] px-2.5 py-1.5"
              />
            </div>
            <div>
              <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('evals.caseCategoryLabel')}</label>
              <select
                value={newCategory}
                onChange={(e) => onCategoryChange(e.target.value)}
                className="w-full rounded-lg border border-[var(--input)] px-2.5 py-1.5"
              >
                {categoryOptions.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </select>
            </div>
          </div>
          <div>
            <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('evals.caseInputLabel')}</label>
            <textarea
              rows={2}
              value={newInput}
              onChange={(e) => onInputChange(e.target.value)}
              className="w-full rounded-lg border border-[var(--input)] px-2.5 py-1.5"
            />
          </div>
          <div>
            <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('evals.caseRefLabel')}</label>
            <input
              value={newRef}
              onChange={(e) => onRefChange(e.target.value)}
              className="w-full rounded-lg border border-[var(--input)] px-2.5 py-1.5"
            />
          </div>
          <div className="grid grid-cols-2 gap-2.5">
            <div>
              <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('evals.caseMustContainLabel')}</label>
              <input
                value={newMustContain}
                onChange={(e) => onMustContainChange(e.target.value)}
                className="w-full rounded-lg border border-[var(--input)] px-2.5 py-1.5"
              />
            </div>
            <div>
              <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('evals.caseMustNotContainLabel')}</label>
              <input
                value={newMustNotContain}
                onChange={(e) => onMustNotContainChange(e.target.value)}
                className="w-full rounded-lg border border-[var(--input)] px-2.5 py-1.5"
              />
            </div>
          </div>
          <label className="flex items-center gap-2 pt-1 text-[var(--foreground)]/85">
            <input
              type="checkbox"
              checked={newCritical}
              onChange={(e) => onCriticalChange(e.target.checked)}
            />
            {t('evals.caseCriticalLabel')}
          </label>
        </div>
        <div className="mt-4 flex justify-end gap-2">
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg border border-[var(--input)] px-3.5 py-1.5 text-xs font-medium text-[var(--foreground)]/85"
          >
            {t('common.cancel')}
          </button>
          <button
            type="button"
            disabled={!newInput.trim()}
            onClick={onSubmit}
            className="cursor-pointer rounded-lg bg-[var(--primary)] px-4 py-1.5 text-xs font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105 disabled:opacity-40"
          >
            {t('evals.saveCaseBtn')}
          </button>
        </div>
      </div>
    </div>
  )
}

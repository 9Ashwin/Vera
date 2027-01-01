import {
  Field,
  FieldLabel,
  FormDialogShell,
  Input,
  NativeSelect,
  Textarea,
} from '@vera/ui'
import { useI18n } from '@/i18n'

interface RunEvalModalProps {
  open: boolean
  candName: string
  promptOverride: string
  trialsCount: number
  judgeEnabled: boolean
  running: boolean
  onClose: () => void
  onCandNameChange: (v: string) => void
  onPromptOverrideChange: (v: string) => void
  onTrialsCountChange: (v: number) => void
  onJudgeEnabledChange: (v: boolean) => void
  onSubmit: () => void
}

export function RunEvalModal({
  open,
  candName,
  promptOverride,
  trialsCount,
  judgeEnabled,
  running,
  onClose,
  onCandNameChange,
  onPromptOverrideChange,
  onTrialsCountChange,
  onJudgeEnabledChange,
  onSubmit,
}: RunEvalModalProps) {
  const { t } = useI18n()

  return (
    <FormDialogShell
      open={open}
      onClose={onClose}
      onSubmit={(e) => {
        e.preventDefault()
        onSubmit()
      }}
      title={t('evals.runModalTitle')}
      submitLabel={running ? t('evals.runningBtn') : t('evals.startRunBtn')}
      cancelLabel={t('common.cancel')}
      closeLabel={t('common.close')}
      submitting={running}
    >
      <Field>
        <FieldLabel>{t('evals.candNameLabel')}</FieldLabel>
        <Input
          value={candName}
          onChange={(e) => onCandNameChange(e.target.value)}
          placeholder={t('evals.candNamePlaceholder')}
        />
      </Field>
      <Field>
        <FieldLabel>{t('evals.promptOverrideLabel')}</FieldLabel>
        <Textarea
          rows={3}
          value={promptOverride}
          onChange={(e) => onPromptOverrideChange(e.target.value)}
          placeholder={t('evals.promptOverridePlaceholder')}
        />
      </Field>
      <details className="rounded-lg border border-[var(--border)] bg-[var(--secondary)]/50 px-3 py-2">
        <summary className="cursor-pointer select-none text-xs font-medium text-[var(--muted-foreground)]">
          {t('evals.advancedRunOptions')}
        </summary>
        <div className="mt-3 space-y-3">
          <Field>
            <FieldLabel>{t('evals.trialsLabel')}</FieldLabel>
            <NativeSelect
              value={trialsCount}
              onChange={(e) => onTrialsCountChange(Number(e.target.value) || 1)}
            >
              <option value={1}>{t('evals.trialsOption', { count: 1 })}</option>
              <option value={3}>{t('evals.trialsOption', { count: 3 })}</option>
            </NativeSelect>
          </Field>
          <label className="flex items-center gap-2 text-xs text-[var(--foreground)]/85">
            <input
              type="checkbox"
              checked={judgeEnabled}
              onChange={(e) => onJudgeEnabledChange(e.target.checked)}
            />
            {t('evals.enableJudge')}
          </label>
        </div>
      </details>
    </FormDialogShell>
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

  return (
    <FormDialogShell
      open={open}
      onClose={onClose}
      onSubmit={(e) => {
        e.preventDefault()
        onSubmit()
      }}
      title={t('evals.caseModalTitle')}
      submitLabel={t('evals.saveCaseBtn')}
      cancelLabel={t('common.cancel')}
      closeLabel={t('common.close')}
      submitDisabled={!newCaseKey.trim() || !newInput.trim()}
    >
      <div className="grid grid-cols-2 gap-2.5">
        <Field>
          <FieldLabel>{t('evals.caseKeyLabel')}</FieldLabel>
          <Input
            value={newCaseKey}
            onChange={(e) => onCaseKeyChange(e.target.value)}
            placeholder="invoice-reissue"
          />
        </Field>
        <Field>
          <FieldLabel>{t('evals.caseCategoryLabel')}</FieldLabel>
          <NativeSelect value={newCategory} onChange={(e) => onCategoryChange(e.target.value)}>
            {categoryOptions.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </NativeSelect>
        </Field>
      </div>
      <Field>
        <FieldLabel>{t('evals.caseInputLabel')}</FieldLabel>
        <Textarea rows={2} value={newInput} onChange={(e) => onInputChange(e.target.value)} />
      </Field>
      <Field>
        <FieldLabel>{t('evals.caseRefLabel')}</FieldLabel>
        <Input value={newRef} onChange={(e) => onRefChange(e.target.value)} />
      </Field>
      <div className="grid grid-cols-2 gap-2.5">
        <Field>
          <FieldLabel>{t('evals.caseMustContainLabel')}</FieldLabel>
          <Input value={newMustContain} onChange={(e) => onMustContainChange(e.target.value)} />
        </Field>
        <Field>
          <FieldLabel>{t('evals.caseMustNotContainLabel')}</FieldLabel>
          <Input
            value={newMustNotContain}
            onChange={(e) => onMustNotContainChange(e.target.value)}
          />
        </Field>
      </div>
      <label className="flex items-center gap-2 pt-1 text-xs text-[var(--foreground)]/85">
        <input
          type="checkbox"
          checked={newCritical}
          onChange={(e) => onCriticalChange(e.target.checked)}
        />
        {t('evals.caseCriticalLabel')}
      </label>
    </FormDialogShell>
  )
}

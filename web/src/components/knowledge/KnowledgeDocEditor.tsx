import { useState } from 'react'
import { Eye, Pencil, Save } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { ModalDialog } from '@vera/ui'
import { KnowledgeGovernanceFields } from '@/components/knowledge/KnowledgeGovernanceFields'
import { MarkdownBody } from '@/components/MarkdownMessage'
import { cn } from '@/components/ui'
import { normalizeDocKind, type KnowledgeDocKind } from '@/lib/knowledgeGovernance'
import type { KnowledgeDoc } from '@/lib/types'

interface CategoryOption {
  id: string
  label: string
}

interface KnowledgeDocEditorProps {
  editorMode: 'create' | 'edit'
  activeDoc: KnowledgeDoc | null
  categoryOptions: CategoryOption[]
  saving: boolean
  editTitle: string
  onChangeTitle: (v: string) => void
  editCategory: string
  onChangeCategory: (v: string) => void
  editSlug: string
  onChangeSlug: (v: string) => void
  editDocKind: KnowledgeDocKind
  onChangeDocKind: (v: KnowledgeDocKind) => void
  editExpiresAt: string
  onChangeExpiresAt: (v: string) => void
  editSimilarQuestions: string
  onChangeSimilarQuestions: (v: string) => void
  editEntityAliases: string
  onChangeEntityAliases: (v: string) => void
  editApplicableScope: string
  onChangeApplicableScope: (v: string) => void
  editOwnerName: string
  onChangeOwnerName: (v: string) => void
  editLinkedTools: string
  onChangeLinkedTools: (v: string) => void
  editContent: string
  onChangeContent: (v: string) => void
  onCancel: () => void
  onSubmit: (e: React.FormEvent) => Promise<void>
}

export function KnowledgeDocEditor({
  editorMode,
  activeDoc,
  categoryOptions,
  saving,
  editTitle,
  onChangeTitle,
  editCategory,
  onChangeCategory,
  editSlug,
  onChangeSlug,
  editDocKind,
  onChangeDocKind,
  editExpiresAt,
  onChangeExpiresAt,
  editSimilarQuestions,
  onChangeSimilarQuestions,
  editEntityAliases,
  onChangeEntityAliases,
  editApplicableScope,
  onChangeApplicableScope,
  editOwnerName,
  onChangeOwnerName,
  editLinkedTools,
  onChangeLinkedTools,
  editContent,
  onChangeContent,
  onCancel,
  onSubmit,
}: KnowledgeDocEditorProps) {
  const { t } = useI18n()
  const [splitPreview, setSplitPreview] = useState(true)

  return (
    <form onSubmit={(e) => void onSubmit(e)} className="flex min-h-0 flex-1 flex-col">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--border)] bg-[var(--card)] px-5 py-3">
        <div className="flex items-center gap-2 text-xs font-semibold text-[var(--foreground)]">
          <Pencil className="h-3.5 w-3.5 text-[var(--primary)]" />
          {editorMode === 'create' ? t('knowledge.newDoc') : `${t('knowledge.edit')}: ${activeDoc?.title ?? ''}`}
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => setSplitPreview((v) => !v)}
            className={cn(
              'inline-flex cursor-pointer items-center gap-1 rounded-lg border px-2.5 py-1 text-xs font-medium transition-colors',
              splitPreview
                ? 'border-[var(--primary)]/25 bg-[var(--primary)]/10 text-[var(--primary)]'
                : 'border-[var(--border)] bg-[var(--card)] text-[var(--muted-foreground)] hover:bg-[var(--secondary)]',
            )}
          >
            <Eye className="h-3.5 w-3.5" />
            {t('knowledge.splitPreview')}
          </button>
          <button
            type="button"
            onClick={onCancel}
            className="cursor-pointer rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1 text-xs font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--secondary)]"
          >
            {t('knowledge.cancel')}
          </button>
          <button
            type="submit"
            disabled={saving || !editTitle.trim() || !editContent.trim()}
            className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--btn-primary)] px-3.5 py-1 text-xs font-medium text-[var(--btn-primary-foreground)] transition-colors hover:bg-[var(--btn-primary-hover)] disabled:opacity-40"
          >
            <Save className="h-3.5 w-3.5" />
            {saving ? t('knowledge.saving') : t('knowledge.saveDoc')}
          </button>
        </div>
      </div>

      <div className="grid grid-cols-12 gap-3 border-b border-[var(--border)] bg-[var(--card)] px-5 py-3">
        <div className="col-span-6">
          <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
            {t('knowledge.titleLabel')}
          </label>
          <input
            required
            value={editTitle}
            onChange={(e) => onChangeTitle(e.target.value)}
            className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-1.5 text-sm text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
          />
        </div>
        <div className="col-span-3">
          <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
            {t('knowledge.categoryLabel')}
          </label>
          <select
            value={editCategory}
            onChange={(e) => onChangeCategory(e.target.value)}
            className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
          >
            {categoryOptions
              .filter((c) => c.id !== '__all__')
              .map((c) => (
                <option key={c.id} value={c.label}>
                  {c.label}
                </option>
              ))}
          </select>
        </div>
        <div className="col-span-3">
          <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
            {t('knowledge.slugLabel')}
          </label>
          <input
            value={editSlug}
            readOnly={editorMode === 'edit'}
            onChange={(e) => onChangeSlug(e.target.value)}
            className={cn(
              'w-full rounded-xl border border-[var(--border)] px-3 py-1.5 font-mono text-xs focus:border-[var(--ring)] focus:outline-none',
              editorMode === 'edit' ? 'bg-[var(--accent)] text-[var(--muted-foreground)]' : 'bg-[var(--secondary)] text-[var(--foreground)] focus:bg-[var(--card)]',
            )}
          />
        </div>
        <div className="col-span-3">
          <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
            {t('knowledge.docKindLabel')}
          </label>
          <select
            value={editDocKind}
            onChange={(e) => onChangeDocKind(normalizeDocKind(e.target.value))}
            className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
          >
            <option value="rule">{t('knowledge.kindRule')}</option>
            <option value="document">{t('knowledge.kindDocument')}</option>
            <option value="faq">{t('knowledge.kindFaq')}</option>
          </select>
        </div>
        <div className="col-span-3">
          <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
            {t('knowledge.expiresAtLabel')}
          </label>
          <input
            type="date"
            value={editExpiresAt}
            onChange={(e) => onChangeExpiresAt(e.target.value)}
            className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
          />
        </div>
        {editDocKind === 'faq' && (
          <div className="col-span-6">
            <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
              {t('knowledge.similarQuestionsLabel')}
            </label>
            <textarea
              rows={2}
              value={editSimilarQuestions}
              onChange={(e) => onChangeSimilarQuestions(e.target.value)}
              placeholder={t('knowledge.similarQuestionsPlaceholder')}
              className="w-full resize-none rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
            />
          </div>
        )}
        <KnowledgeGovernanceFields
          entityAliases={editEntityAliases}
          onChangeEntityAliases={onChangeEntityAliases}
          applicableScope={editApplicableScope}
          onChangeApplicableScope={onChangeApplicableScope}
          ownerName={editOwnerName}
          onChangeOwnerName={onChangeOwnerName}
          linkedTools={editLinkedTools}
          onChangeLinkedTools={onChangeLinkedTools}
          versionNo={activeDoc?.version_no}
          isEditingExisting={editorMode === 'edit'}
        />
      </div>

      <div
        className={cn(
          'grid min-h-0 flex-1 overflow-hidden',
          splitPreview ? 'grid-cols-2 divide-x divide-[var(--border)]/80' : 'grid-cols-1',
        )}
      >
        <textarea
          required
          value={editContent}
          onChange={(e) => onChangeContent(e.target.value)}
          placeholder="# Policy Title"
          className="h-full w-full resize-none bg-[var(--card)] p-5 font-mono text-xs leading-relaxed text-[var(--foreground)] focus:outline-none"
        />
        {splitPreview && (
          <div className="h-full overflow-y-auto bg-[var(--secondary)]/60 p-5">
            <div className="mb-2 text-[11px] font-medium text-[var(--muted-foreground)]">{t('knowledge.splitPreview')}</div>
            <div className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5 shadow-2xs">
              {editContent.trim() ? (
                <MarkdownBody content={editContent} />
              ) : (
                <p className="text-xs text-[var(--muted-foreground)]">{t('knowledge.contentLabel')}</p>
              )}
            </div>
          </div>
        )}
      </div>
    </form>
  )
}

interface KnowledgeImportURLModalProps {
  token: string
  open: boolean
  onClose: () => void
  onError: (msg: string | null) => void
  onImported: (doc: KnowledgeDoc) => Promise<void>
}

export function KnowledgeImportURLModal({
  token,
  open,
  onClose,
  onError,
  onImported,
}: KnowledgeImportURLModalProps) {
  const { t } = useI18n()
  const [importUrl, setImportUrl] = useState('')
  const [importUrlTitle, setImportUrlTitle] = useState('')
  const [importUrlCat, setImportUrlCat] = useState('')
  const [importingUrl, setImportingUrl] = useState(false)

  return (
    <ModalDialog
      open={open}
      onClose={() => !importingUrl && onClose()}
      title={t('knowledge.importUrlTitle')}
    >
      <div className="space-y-3">
        <div>
          <input
            type="url"
            value={importUrl}
            onChange={(e) => setImportUrl(e.target.value)}
            placeholder={t('knowledge.importUrlPlaceholder')}
            className="w-full rounded-lg border border-[var(--border)] px-3 py-2 text-xs text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none"
          />
          <p className="mt-1 text-[11px] text-[var(--muted-foreground)]">{t('knowledge.importUrlHint')}</p>
        </div>
        <input
          type="text"
          value={importUrlTitle}
          onChange={(e) => setImportUrlTitle(e.target.value)}
          placeholder={t('knowledge.importUrlTitlePlaceholder')}
          className="w-full rounded-lg border border-[var(--border)] px-3 py-2 text-xs text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none"
        />
        <input
          type="text"
          value={importUrlCat}
          onChange={(e) => setImportUrlCat(e.target.value)}
          placeholder={t('knowledge.importUrlCategoryPlaceholder')}
          className="w-full rounded-lg border border-[var(--border)] px-3 py-2 text-xs text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none"
        />
        <div className="flex justify-end gap-2 pt-1">
          <button
            type="button"
            disabled={importingUrl}
            onClick={onClose}
            className="rounded-lg border border-[var(--border)] px-3 py-1.5 text-xs font-medium text-[var(--muted-foreground)] hover:bg-[var(--secondary)]"
          >
            {t('knowledge.cancel')}
          </button>
          <button
            type="button"
            disabled={importingUrl || !importUrl.trim()}
            onClick={async () => {
              setImportingUrl(true)
              onError(null)
              try {
                const doc = await deskApi.importKnowledgeURL(token, {
                  url: importUrl.trim(),
                  title: importUrlTitle.trim() || undefined,
                  category: importUrlCat.trim() || undefined,
                })
                setImportUrl('')
                setImportUrlTitle('')
                setImportUrlCat('')
                onClose()
                await onImported(doc)
              } catch (err: unknown) {
                onError(err instanceof Error ? err.message : t('knowledge.saveFailed'))
              } finally {
                setImportingUrl(false)
              }
            }}
            className="rounded-lg bg-[var(--primary)] px-3.5 py-1.5 text-xs font-medium text-white hover:brightness-105 disabled:opacity-40"
          >
            {importingUrl ? t('knowledge.importUrlFetching') : t('knowledge.importUrlSubmit')}
          </button>
        </div>
      </div>
    </ModalDialog>
  )
}

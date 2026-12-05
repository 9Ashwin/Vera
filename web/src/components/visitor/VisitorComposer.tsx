import { ArrowUp, Camera, Package, Square } from 'lucide-react'
import { useI18n } from '@/i18n'
import type { PendingLocalImage } from '@/lib/imageFiles'
import { useComposerMediaActions } from '@/hooks/useComposerMediaActions'
import { PendingImageStrip } from '@/components/composer/PendingImageStrip'
import { cn } from '@/components/ui'

interface VisitorComposerProps {
  embedMode: boolean
  input: string
  onChangeInput: (val: string) => void
  pendingImages: PendingLocalImage[]
  onAddImages: (files: File[]) => void
  onRemoveImage: (id: string) => void
  onPreviewImage?: (url: string) => void
  sending: boolean
  onSend: () => Promise<void>
  onStopGenerating: () => Promise<void>
  onOpenOrderPicker: () => void
  onNotice: (msg: string | null) => void
  storeDisplayLabel: string
  buyerDisplayLabel: string
  statusDotClass: string
  statusText: string
}

export function VisitorComposer({
  embedMode,
  input,
  onChangeInput,
  pendingImages,
  onAddImages,
  onRemoveImage,
  onPreviewImage,
  sending,
  onSend,
  onStopGenerating,
  onOpenOrderPicker,
  onNotice,
  storeDisplayLabel,
  buyerDisplayLabel,
  statusDotClass,
  statusText,
}: VisitorComposerProps) {
  const { t } = useI18n()
  const {
    fileInputRef,
    dragActive,
    openFilePicker,
    handleFileInputChange,
    handlePaste,
    dragHandlers,
  } = useComposerMediaActions({
    currentCount: pendingImages.length,
    onAddValidImages: onAddImages,
    onNotice,
  })

  return (
    <div className="shrink-0 bg-gradient-to-t from-[var(--background)] via-[var(--background)]/95 to-transparent pb-3 pt-2">
      <div className={cn('mx-auto w-full', embedMode ? 'px-3' : 'max-w-[46rem] px-4 sm:px-6')}>
        <PendingImageStrip
          images={pendingImages}
          onRemove={onRemoveImage}
          onPreview={onPreviewImage}
        />

        <input
          ref={fileInputRef}
          type="file"
          multiple
          accept="image/png,image/jpeg,image/webp,image/gif"
          onChange={handleFileInputChange}
          className="hidden"
        />

        <form
          onSubmit={(e) => {
            e.preventDefault()
            void onSend()
          }}
          {...dragHandlers}
          className={cn(
            'composer-glass relative rounded-2xl px-3.5 pb-2.5 pt-3 transition-[border-color,box-shadow] focus-within:border-[var(--ring)]/55 focus-within:ring-2 focus-within:ring-[var(--ring)]/18',
            dragActive && 'border-[var(--primary)] ring-2 ring-[var(--primary)]/25',
          )}
        >
          {dragActive && (
            <div className="pointer-events-none mb-2 flex items-center justify-center rounded-xl border border-dashed border-[var(--primary)]/50 bg-[var(--primary)]/8 px-3 py-1.5 text-[12px] font-medium text-[var(--primary)]">
              {t('visitor.dropImageHint')}
            </div>
          )}

          <textarea
            rows={embedMode ? 1 : 2}
            value={input}
            onChange={(e) => onChangeInput(e.target.value)}
            onPaste={handlePaste}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.shiftKey) {
                e.preventDefault()
                void onSend()
              }
            }}
            placeholder={t('visitor.inputPlaceholder')}
            className="w-full resize-none bg-transparent text-[14px] leading-relaxed text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:outline-none"
          />
          <div className="mt-1.5 flex items-center justify-between gap-2">
            <div className="flex items-center gap-0.5">
              <button
                type="button"
                onClick={openFilePicker}
                title={t('visitor.sendPhotoTitle')}
                className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-lg px-2 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
              >
                <Camera className="h-3.5 w-3.5" />
                <span>{t('visitor.sendPhoto')}</span>
              </button>
              <button
                type="button"
                onClick={onOpenOrderPicker}
                className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-lg px-2 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
              >
                <Package className="h-3.5 w-3.5" />
                <span>{t('visitor.sendOrder')}</span>
              </button>
            </div>

            {sending && !input.trim() && pendingImages.length === 0 ? (
              <button
                type="button"
                onClick={() => void onStopGenerating()}
                className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-full bg-[var(--destructive)] text-white shadow-xs transition-[filter,transform] hover:brightness-105 active:scale-[0.95]"
                title={t('visitor.stopGenerating')}
                aria-label={t('visitor.stopGenerating')}
              >
                <Square className="h-3 w-3 fill-current" />
              </button>
            ) : (
              <button
                type="submit"
                disabled={!input.trim() && pendingImages.length === 0}
                className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-full bg-[var(--primary)] text-[var(--primary-foreground)] shadow-xs inset-shadow-[0_1px_rgb(255_255_255/16%)] transition-[filter,transform] hover:brightness-105 active:scale-[0.95] disabled:opacity-30"
                title={t('visitor.sendTitle')}
                aria-label={t('visitor.sendTitle')}
              >
                <ArrowUp className="h-4 w-4" />
              </button>
            )}
          </div>
        </form>

        {/* Whisper-Quiet ContextStrip below Composer */}
        {!embedMode && (
          <div className="mt-1.5 flex items-center justify-between gap-3 px-2 text-[11.5px] text-[var(--muted-foreground)]">
            <div className="flex min-w-0 items-center gap-1.5 truncate">
              <span className="truncate">{storeDisplayLabel}</span>
              <span className="opacity-50">·</span>
              <span className="truncate">{buyerDisplayLabel}</span>
            </div>
            <div className="flex shrink-0 items-center gap-1.5">
              <span className={cn('h-1.5 w-1.5 rounded-full', statusDotClass)} />
              <span>{statusText}</span>
            </div>
          </div>
        )}
      </div>
    </div>
  )
}

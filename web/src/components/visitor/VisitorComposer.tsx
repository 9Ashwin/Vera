import { useRef, useState } from 'react'
import { ArrowUp, Camera, Package, Square, X } from 'lucide-react'
import { visitorApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type { UploadedAttachment } from '@/lib/types'
import { cn } from '@/components/ui'

interface VisitorComposerProps {
  token: string
  activeConvId?: string
  embedMode: boolean
  input: string
  onChangeInput: (val: string) => void
  pendingImages: UploadedAttachment[]
  onChangePendingImages: React.Dispatch<React.SetStateAction<UploadedAttachment[]>>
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
  token,
  activeConvId,
  embedMode,
  input,
  onChangeInput,
  pendingImages,
  onChangePendingImages,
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
  const [uploadingImg, setUploadingImg] = useState(false)
  const imgInputRef = useRef<HTMLInputElement>(null)

  const handleImagePick = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file || !token) return
    setUploadingImg(true)
    onNotice(null)
    try {
      const uploaded = await visitorApi.uploadAttachment(token, file, activeConvId)
      onChangePendingImages((prev) => [...prev, uploaded])
    } catch (err: unknown) {
      onNotice(err instanceof Error ? err.message : t('visitor.uploadFailedNotice'))
    } finally {
      setUploadingImg(false)
      e.target.value = ''
    }
  }

  return (
    <div className="shrink-0 bg-gradient-to-t from-[var(--background)] via-[var(--background)]/95 to-transparent pb-3 pt-2">
      <div className={cn('mx-auto w-full', embedMode ? 'px-3' : 'max-w-[46rem] px-4 sm:px-6')}>
        {pendingImages.length > 0 && (
          <div className="mb-2 flex gap-2 overflow-x-auto pb-1">
            {pendingImages.map((img) => (
              <div key={img.id} className="relative shrink-0">
                <img
                  src={img.url}
                  alt={img.filename}
                  className="h-14 w-14 rounded-xl border border-[var(--border)] object-cover"
                />
                <button
                  type="button"
                  onClick={() => onChangePendingImages((prev) => prev.filter((x) => x.id !== img.id))}
                  className="absolute -top-1.5 -right-1.5 flex h-5 w-5 cursor-pointer items-center justify-center rounded-full bg-[var(--foreground)] text-[var(--background)]"
                  aria-label={t('common.delete')}
                >
                  <X className="h-3 w-3" />
                </button>
              </div>
            ))}
          </div>
        )}

        <input
          ref={imgInputRef}
          type="file"
          accept="image/png,image/jpeg,image/webp,image/gif"
          onChange={(e) => void handleImagePick(e)}
          className="hidden"
        />

        <form
          onSubmit={(e) => {
            e.preventDefault()
            void onSend()
          }}
          className="composer-glass rounded-2xl px-3.5 pb-2.5 pt-3 transition-[border-color,box-shadow] focus-within:border-[var(--ring)]/55 focus-within:ring-2 focus-within:ring-[var(--ring)]/18"
        >
          <textarea
            rows={embedMode ? 1 : 2}
            value={input}
            onChange={(e) => onChangeInput(e.target.value)}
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
                onClick={() => imgInputRef.current?.click()}
                disabled={uploadingImg}
                className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-lg px-2 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] disabled:opacity-50"
              >
                <Camera className="h-3.5 w-3.5" />
                <span>{uploadingImg ? t('visitor.analyzingPhoto') : t('visitor.sendPhoto')}</span>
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

import { useEffect, useState } from 'react'
import { ArrowUp, Camera, Lock, Zap } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type { CannedResponseRecord } from '@/lib/types'
import type { PendingLocalImage } from '@/lib/imageFiles'
import { useComposerMediaActions } from '@/hooks/useComposerMediaActions'
import { PendingImageStrip } from '@/components/composer/PendingImageStrip'
import { Kbd, PopoverPanel, cn } from '@vera/ui'

const CANNED_REPLIES_ZH = [
  '您好，人工坐席已接手处理，正在为您核实单据。',
  '已为您加急联系物流核查，结果将在 2 小时内同步您。',
  '您的退款审批已通过，款项将在 1-3 个工作日原路退回。',
]

const CANNED_REPLIES_EN = [
  'Hello! A human support specialist has taken over and is reviewing your order details now.',
  'We have escalated your shipment with the carrier hub and will update you within 2 hours.',
  'Your refund has been approved and will return to your original payment method within 1-3 business days.',
]

interface WorkbenchComposerProps {
  token: string
  composer: string
  onChangeComposer: (val: string) => void
  visibility: 'public' | 'internal'
  onChangeVisibility: (v: 'public' | 'internal') => void
  pendingImages: PendingLocalImage[]
  onAddImages: (files: File[]) => void
  onRemoveImage: (id: string) => void
  onPreviewImage?: (url: string) => void
  onNotice?: (msg: string | null) => void
  busy: boolean
  onReply: () => void
}

export function WorkbenchComposer({
  token,
  composer,
  onChangeComposer,
  visibility,
  onChangeVisibility,
  pendingImages,
  onAddImages,
  onRemoveImage,
  onPreviewImage,
  onNotice,
  busy,
  onReply,
}: WorkbenchComposerProps) {
  const { locale, t } = useI18n()
  const cannedReplies = locale === 'en' ? CANNED_REPLIES_EN : CANNED_REPLIES_ZH
  const [cannedOpen, setCannedOpen] = useState(false)
  const [cannedItems, setCannedItems] = useState<CannedResponseRecord[]>([])
  const [cannedIdx, setCannedIdx] = useState(0)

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

  useEffect(() => {
    if (!token) return
    deskApi.listCannedResponses(token).then(setCannedItems).catch(() => {})
  }, [token])

  const effectiveCanned =
    cannedItems.length > 0
      ? cannedItems
      : cannedReplies.map((content, i) => ({
          id: `fallback-${i}`,
          short_code: `q${i + 1}`,
          title: content.slice(0, 18),
          content,
          category: 'general',
          updated_at: '',
        }))

  const slashFilter = composer.startsWith('/') ? composer.slice(1).trim().toLowerCase() : ''
  const filteredCanned = slashFilter
    ? effectiveCanned.filter(
        (item) =>
          item.short_code.toLowerCase().includes(slashFilter) ||
          item.title.toLowerCase().includes(slashFilter) ||
          item.content.toLowerCase().includes(slashFilter),
      )
    : effectiveCanned

  return (
    <div className="shrink-0 bg-gradient-to-t from-[var(--background)] via-[var(--background)]/95 to-transparent px-4 pb-4 pt-2 sm:px-6">
      <div className="mx-auto max-w-[46rem]">
        <PendingImageStrip
          images={pendingImages}
          onRemove={onRemoveImage}
          onPreview={onPreviewImage}
          disabled={busy}
        />

        <input
          ref={fileInputRef}
          type="file"
          multiple
          accept="image/png,image/jpeg,image/webp,image/gif"
          onChange={handleFileInputChange}
          className="hidden"
        />

        <div
          {...dragHandlers}
          className={cn(
            'relative rounded-2xl transition-[border-color,box-shadow]',
            visibility === 'internal'
              ? 'border border-[var(--warning)]/40 bg-[var(--warning-surface)]'
              : 'composer-glass focus-within:border-[var(--ring)]/55 focus-within:ring-2 focus-within:ring-[var(--ring)]/18',
            dragActive && 'border-[var(--primary)] ring-2 ring-[var(--primary)]/25',
          )}
        >
          {dragActive && (
            <div className="pointer-events-none mx-3.5 mt-3 flex items-center justify-center rounded-xl border border-dashed border-[var(--primary)]/50 bg-[var(--primary)]/8 px-3 py-1.5 text-[12px] font-medium text-[var(--primary)]">
              {t('wb.dropImageHint')}
            </div>
          )}

          <textarea
            rows={2}
            value={composer}
            onPaste={handlePaste}
            onChange={(e) => {
              const val = e.target.value
              onChangeComposer(val)
              if (val.startsWith('/')) {
                setCannedOpen(true)
                setCannedIdx(0)
              } else if (cannedOpen && !val.startsWith('/')) {
                setCannedOpen(false)
              }
              e.currentTarget.style.height = 'auto'
              e.currentTarget.style.height = `${Math.min(e.currentTarget.scrollHeight, 150)}px`
            }}
            onKeyDown={(e) => {
              if (cannedOpen && filteredCanned.length > 0) {
                if (e.key === 'ArrowDown') {
                  e.preventDefault()
                  setCannedIdx((idx) => (idx + 1) % filteredCanned.length)
                  return
                }
                if (e.key === 'ArrowUp') {
                  e.preventDefault()
                  setCannedIdx((idx) => (idx - 1 + filteredCanned.length) % filteredCanned.length)
                  return
                }
                if ((e.key === 'Enter' || e.key === 'Tab') && !e.metaKey && !e.ctrlKey && composer.startsWith('/')) {
                  e.preventDefault()
                  const chosen = filteredCanned[Math.min(cannedIdx, filteredCanned.length - 1)]
                  if (chosen) {
                    onChangeComposer(chosen.content)
                    setCannedOpen(false)
                  }
                  return
                }
                if (e.key === 'Escape') {
                  e.preventDefault()
                  setCannedOpen(false)
                  return
                }
              }
              if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                e.preventDefault()
                onReply()
              }
            }}
            placeholder={
              visibility === 'internal'
                ? t('wb.notePlaceholder')
                : t('wb.replyPlaceholder')
            }
            className="w-full resize-none bg-transparent px-4 pb-1 pt-3 text-[14px] leading-relaxed text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:outline-none"
          />
          <div className="flex items-center justify-between px-3 py-2">
            <div className="flex items-center gap-1">
              <div className="inline-flex items-center rounded-lg border border-[var(--border)] bg-[var(--accent)] p-0.5">
                <button
                  type="button"
                  onClick={() => onChangeVisibility('public')}
                  className={cn(
                    'cursor-pointer rounded-md px-2 py-0.5 text-[11.5px] font-medium transition-colors',
                    visibility === 'public'
                      ? 'bg-[var(--card)] text-[var(--foreground)] shadow-2xs'
                      : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                  )}
                >
                  {t('wb.publicReply')}
                </button>
                <button
                  type="button"
                  onClick={() => onChangeVisibility('internal')}
                  className={cn(
                    'inline-flex cursor-pointer items-center gap-1 rounded-md px-2 py-0.5 text-[11.5px] font-medium transition-colors',
                    visibility === 'internal'
                      ? 'bg-[var(--warning)]/20 text-[var(--warning-foreground)]'
                      : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                  )}
                >
                  <Lock className="h-3 w-3" />
                  {t('wb.internalNote')}
                </button>
              </div>

              <button
                type="button"
                onClick={openFilePicker}
                title={t('wb.sendPhotoTitle')}
                className="ml-0.5 inline-flex h-7 cursor-pointer items-center gap-1 rounded-lg px-2 text-[11.5px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
              >
                <Camera className="h-3.5 w-3.5" />
                <span>{t('wb.sendPhoto')}</span>
              </button>

              <div className="relative">
                <button
                  type="button"
                  onClick={() => setCannedOpen((v) => !v)}
                  className={cn(
                    'inline-flex h-7 cursor-pointer items-center gap-1 rounded-lg px-2 text-[11.5px] font-medium transition-colors',
                    cannedOpen
                      ? 'bg-[var(--accent)] text-[var(--foreground)]'
                      : 'text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
                  )}
                >
                  <Zap className="h-3 w-3" />
                  {t('wb.quickReplies')}
                </button>
                <PopoverPanel
                  open={cannedOpen}
                  onClose={() => setCannedOpen(false)}
                  className="absolute bottom-9 left-0 max-h-72 w-96 overflow-y-auto p-1.5"
                >
                  {filteredCanned.map((item, idx) => (
                    <button
                      key={item.id}
                      type="button"
                      onClick={() => {
                        onChangeComposer(item.content)
                        setCannedOpen(false)
                      }}
                      className={cn(
                        'block w-full cursor-pointer rounded-lg px-3 py-2 text-left text-xs transition-colors',
                        idx === cannedIdx && composer.startsWith('/')
                          ? 'bg-[var(--accent)] text-[var(--foreground)]'
                          : 'text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
                      )}
                    >
                      <div className="mb-0.5 flex items-center gap-2">
                        <span className="rounded bg-[var(--accent)] px-1.5 py-0.5 font-mono text-[10px] font-semibold text-[var(--foreground)]">
                          /{item.short_code}
                        </span>
                        <span className="truncate font-medium text-[var(--foreground)]">
                          {item.title}
                        </span>
                      </div>
                      <div className="line-clamp-2 text-[11px] text-[var(--muted-foreground)]">
                        {item.content}
                      </div>
                    </button>
                  ))}
                </PopoverPanel>
              </div>
            </div>

            <div className="flex items-center gap-2">
              <span className="hidden items-center gap-1 text-[10px] text-[var(--muted-foreground)] sm:inline-flex">
                <Kbd>⌘↵</Kbd>
              </span>
              <button
                type="button"
                disabled={busy || (!composer.trim() && pendingImages.length === 0)}
                onClick={onReply}
                title={visibility === 'internal' ? t('wb.internalNote') : t('wb.publicReply')}
                aria-label={visibility === 'internal' ? t('wb.internalNote') : t('wb.publicReply')}
                className={cn(
                  'flex h-7 w-7 cursor-pointer items-center justify-center rounded-full text-white shadow-xs transition-[filter,transform] active:scale-[0.95] disabled:opacity-30',
                  visibility === 'internal'
                    ? 'bg-amber-600 hover:brightness-105'
                    : 'bg-[var(--primary)] inset-shadow-[0_1px_rgb(255_255_255/16%)] hover:brightness-105',
                )}
              >
                <ArrowUp className="h-4 w-4" />
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}

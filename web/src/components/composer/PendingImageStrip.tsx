import { X } from 'lucide-react'
import { useI18n } from '@/i18n'
import type { PendingLocalImage } from '@/lib/imageFiles'

interface PendingImageStripProps {
  images: PendingLocalImage[]
  onRemove: (id: string) => void
  onPreview?: (previewUrl: string) => void
  disabled?: boolean
}

export function PendingImageStrip({
  images,
  onRemove,
  onPreview,
  disabled = false,
}: PendingImageStripProps) {
  const { t } = useI18n()
  if (images.length === 0) return null

  return (
    <div className="mb-2 flex gap-2 overflow-x-auto pb-1">
      {images.map((img) => (
        <div key={img.id} className="group/thumb relative shrink-0">
          <button
            type="button"
            onClick={() => onPreview?.(img.previewUrl)}
            className="block cursor-pointer overflow-hidden rounded-xl border border-[var(--border)] bg-[var(--card)]"
            aria-label={t('visitor.previewImageAlt')}
          >
            <img
              src={img.previewUrl}
              alt={img.filename}
              className="h-14 w-14 object-cover transition-transform duration-150 group-hover/thumb:scale-105"
            />
          </button>
          <button
            type="button"
            disabled={disabled}
            onClick={() => onRemove(img.id)}
            className="absolute -top-1.5 -right-1.5 flex h-5 w-5 cursor-pointer items-center justify-center rounded-full bg-[var(--foreground)] text-[var(--background)] shadow-xs transition-opacity disabled:opacity-40"
            aria-label={t('common.delete')}
          >
            <X className="h-3 w-3" />
          </button>
        </div>
      ))}
    </div>
  )
}

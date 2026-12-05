import { useRef, useState } from 'react'
import { useI18n } from '@/i18n'
import {
  MAX_COMPOSER_IMAGES,
  extractClipboardImages,
  splitValidImageFiles,
} from '@/lib/imageFiles'

interface UseComposerMediaActionsOptions {
  currentCount: number
  onAddValidImages: (files: File[]) => void
  onNotice?: (msg: string | null) => void
}

function hasFileDragPayload(e: React.DragEvent): boolean {
  const types = e.dataTransfer?.types
  if (!types) return false
  return Array.from(types).includes('Files')
}

export function useComposerMediaActions({
  currentCount,
  onAddValidImages,
  onNotice,
}: UseComposerMediaActionsOptions) {
  const { t } = useI18n()
  const fileInputRef = useRef<HTMLInputElement>(null)
  const dragDepthRef = useRef(0)
  const [dragActive, setDragActive] = useState(false)

  const acceptFiles = (rawFiles: File[]) => {
    if (rawFiles.length === 0) return
    onNotice?.(null)
    const { valid, unsupportedCount, oversizedCount, overflowCount } = splitValidImageFiles(
      rawFiles,
      currentCount,
      MAX_COMPOSER_IMAGES,
    )
    if (valid.length > 0) {
      onAddValidImages(valid)
    }
    if (oversizedCount > 0) {
      onNotice?.(t('visitor.imageTooLargeNotice'))
    } else if (unsupportedCount > 0) {
      onNotice?.(t('visitor.unsupportedImageNotice'))
    } else if (overflowCount > 0) {
      onNotice?.(t('visitor.tooManyImagesNotice'))
    }
  }

  const handleFileInputChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    acceptFiles(Array.from(e.target.files ?? []))
    e.target.value = ''
  }

  const handlePaste = (e: React.ClipboardEvent<HTMLTextAreaElement>) => {
    const { images, shouldPreventDefault } = extractClipboardImages(e.clipboardData)
    if (images.length === 0) return
    if (shouldPreventDefault) {
      e.preventDefault()
    }
    acceptFiles(images)
  }

  const dragHandlers = {
    onDragEnter: (e: React.DragEvent) => {
      if (!hasFileDragPayload(e)) return
      e.preventDefault()
      dragDepthRef.current += 1
      setDragActive(true)
    },
    onDragOver: (e: React.DragEvent) => {
      if (!hasFileDragPayload(e)) return
      e.preventDefault()
      if (e.dataTransfer) {
        e.dataTransfer.dropEffect = 'copy'
      }
    },
    onDragLeave: (e: React.DragEvent) => {
      if (!hasFileDragPayload(e)) return
      e.preventDefault()
      dragDepthRef.current = Math.max(0, dragDepthRef.current - 1)
      if (dragDepthRef.current === 0) {
        setDragActive(false)
      }
    },
    onDrop: (e: React.DragEvent) => {
      if (!hasFileDragPayload(e)) return
      e.preventDefault()
      dragDepthRef.current = 0
      setDragActive(false)
      acceptFiles(Array.from(e.dataTransfer?.files ?? []))
    },
  }

  return {
    fileInputRef,
    dragActive,
    openFilePicker: () => fileInputRef.current?.click(),
    handleFileInputChange,
    handlePaste,
    dragHandlers,
  }
}

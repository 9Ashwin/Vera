import type { UploadedAttachment } from './types'

export const MAX_IMAGE_UPLOAD_BYTES = 10 * 1024 * 1024 // 10 MB, matches backend attachments.MaxUploadBytes
export const MAX_COMPOSER_IMAGES = 5

export const SUPPORTED_IMAGE_MIME_TYPES = new Set([
  'image/png',
  'image/jpeg',
  'image/webp',
  'image/gif',
])

const SUPPORTED_EXT_RE = /\.(png|jpe?g|webp|gif)$/i

export interface PendingLocalImage {
  id: string
  file: File
  previewUrl: string
  filename: string
}

export interface ClipboardItemLike {
  kind: string
  type: string
  getAsFile?: () => File | null
}

export interface ClipboardDataLike {
  items?: ArrayLike<ClipboardItemLike> | null
  files?: ArrayLike<File> | null
  getData?: (format: string) => string
}

export interface ExtractedClipboardImages {
  images: File[]
  shouldPreventDefault: boolean
}

export interface SplitValidImagesResult {
  valid: File[]
  unsupportedCount: number
  oversizedCount: number
  overflowCount: number
}

function extForImageFile(file: File): string {
  switch (file.type.toLowerCase()) {
    case 'image/png':
      return 'png'
    case 'image/jpeg':
      return 'jpg'
    case 'image/webp':
      return 'webp'
    case 'image/gif':
      return 'gif'
    default: {
      const m = file.name.match(SUPPORTED_EXT_RE)
      return m ? m[1].toLowerCase().replace('jpeg', 'jpg') : 'png'
    }
  }
}

export function isSupportedImageFile(file: File): boolean {
  const mime = file.type.toLowerCase().trim()
  if (mime) {
    return SUPPORTED_IMAGE_MIME_TYPES.has(mime)
  }
  return SUPPORTED_EXT_RE.test(file.name)
}

export function normalizeImageFile(file: File, index = 0): File {
  const trimmed = file.name.trim()
  if (trimmed) return file
  const ext = extForImageFile(file)
  const suffix = index > 0 ? `-${index + 1}` : ''
  const name = `pasted-image-${Date.now()}${suffix}.${ext}`
  return new File([file], name, {
    type: file.type || (ext === 'jpg' ? 'image/jpeg' : `image/${ext}`),
    lastModified: file.lastModified || Date.now(),
  })
}

export function extractClipboardImages(
  clipboardData: ClipboardDataLike | null | undefined,
): ExtractedClipboardImages {
  if (!clipboardData) {
    return { images: [], shouldPreventDefault: false }
  }

  const images: File[] = []
  const items = clipboardData.items ? Array.from(clipboardData.items) : []
  for (const item of items) {
    if (item.kind === 'file' && item.type.toLowerCase().startsWith('image/')) {
      const file = item.getAsFile?.()
      if (file) images.push(file)
    }
  }

  if (images.length === 0 && clipboardData.files) {
    for (const file of Array.from(clipboardData.files)) {
      if (file.type.toLowerCase().startsWith('image/') || SUPPORTED_EXT_RE.test(file.name)) {
        images.push(file)
      }
    }
  }

  if (images.length === 0) {
    return { images: [], shouldPreventDefault: false }
  }

  const plainText = (clipboardData.getData?.('text/plain') ?? '').trim()
  const shouldPreventDefault =
    plainText === '' || images.some((f) => f.name.trim() !== '' && f.name.trim() === plainText)

  return { images, shouldPreventDefault }
}

export function splitValidImageFiles(
  files: Iterable<File>,
  currentCount: number,
  maxCount = MAX_COMPOSER_IMAGES,
): SplitValidImagesResult {
  const valid: File[] = []
  let unsupportedCount = 0
  let oversizedCount = 0
  let overflowCount = 0

  for (const rawFile of files) {
    if (!isSupportedImageFile(rawFile)) {
      unsupportedCount++
      continue
    }
    if (rawFile.size <= 0 || rawFile.size > MAX_IMAGE_UPLOAD_BYTES) {
      oversizedCount++
      continue
    }
    if (currentCount + valid.length >= maxCount) {
      overflowCount++
      continue
    }
    valid.push(normalizeImageFile(rawFile, valid.length))
  }

  return { valid, unsupportedCount, oversizedCount, overflowCount }
}

export function createPendingLocalImages(files: File[]): PendingLocalImage[] {
  return files.map((file, idx) => ({
    id: `local-img-${Date.now()}-${idx}-${Math.random().toString(36).slice(2, 7)}`,
    file,
    previewUrl: URL.createObjectURL(file),
    filename: file.name,
  }))
}

export function revokePendingLocalImages(items: Iterable<PendingLocalImage>): void {
  for (const item of items) {
    if (item.previewUrl.startsWith('blob:')) {
      URL.revokeObjectURL(item.previewUrl)
    }
  }
}

export function pendingToOptimisticAttachments(items: PendingLocalImage[]): UploadedAttachment[] {
  return items.map((item) => ({
    id: item.id,
    filename: item.filename,
    mime_type: item.file.type || 'image/png',
    size_bytes: item.file.size,
    url: item.previewUrl,
    analysis_text: '',
  }))
}

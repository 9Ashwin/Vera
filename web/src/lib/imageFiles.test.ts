import { describe, expect, it } from 'vitest'
import {
  MAX_IMAGE_UPLOAD_BYTES,
  extractClipboardImages,
  normalizeImageFile,
  splitValidImageFiles,
} from './imageFiles'

function makeFile(name: string, type: string, sizeBytes = 1024): File {
  const buf = new Uint8Array(Math.min(sizeBytes, 16))
  const f = new File([buf], name, { type })
  Object.defineProperty(f, 'size', { value: sizeBytes })
  return f
}

describe('imageFiles helpers', () => {
  it('extracts pasted screenshots from clipboard items and prevents default when plain text is empty', () => {
    const screenshot = makeFile('', 'image/png', 2048)
    const res = extractClipboardImages({
      items: [{ kind: 'file', type: 'image/png', getAsFile: () => screenshot }],
      getData: () => '',
    })
    expect(res.images).toHaveLength(1)
    expect(res.shouldPreventDefault).toBe(true)

    const normalized = normalizeImageFile(res.images[0])
    expect(normalized.name).toMatch(/^pasted-image-.*\.png$/)
  })

  it('prevents default when OS file paste injects matching filename text, but preserves mixed rich text paste', () => {
    const finderImg = makeFile('receipt.jpg', 'image/jpeg', 4096)
    const finderPaste = extractClipboardImages({
      files: [finderImg],
      getData: () => 'receipt.jpg',
    })
    expect(finderPaste.images).toHaveLength(1)
    expect(finderPaste.shouldPreventDefault).toBe(true)

    const mixedPaste = extractClipboardImages({
      items: [
        { kind: 'string', type: 'text/plain' },
        { kind: 'file', type: 'image/png', getAsFile: () => finderImg },
      ],
      getData: () => '请看这张订单破损截图',
    })
    expect(mixedPaste.images).toHaveLength(1)
    expect(mixedPaste.shouldPreventDefault).toBe(false)
  })

  it('filters unsupported types, >10MB images, and enforces max composer count', () => {
    const files = [
      makeFile('icon.svg', 'image/svg+xml', 500),
      makeFile('huge.png', 'image/png', MAX_IMAGE_UPLOAD_BYTES + 1),
      makeFile('empty.png', 'image/png', 0),
      makeFile('ok-1.png', 'image/png', 1024),
      makeFile('ok-2.webp', 'image/webp', 2048),
      makeFile('ok-3.jpg', 'image/jpeg', 2048),
    ]

    const split = splitValidImageFiles(files, 3, 5)
    expect(split.unsupportedCount).toBe(1)
    expect(split.oversizedCount).toBe(2)
    expect(split.overflowCount).toBe(1)
    expect(split.valid).toHaveLength(2)
    expect(split.valid.map((f) => f.name)).toEqual(['ok-1.png', 'ok-2.webp'])
  })
})

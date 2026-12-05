import { readFileSync } from 'node:fs'
import path from 'node:path'
import { afterEach, describe, expect, it } from 'vitest'
import { getDeskPortalUrl, getVisitorEmbedUrl, getVisitorPortalUrl } from './portal'

const origWindow = (globalThis as { window?: unknown }).window

describe('portal URL builders', () => {
  afterEach(() => {
    if (origWindow === undefined) {
      delete (globalThis as { window?: unknown }).window
    } else {
      ;(globalThis as { window?: unknown }).window = origWindow
    }
  })

  it('builds relative portal URLs omitting default workspace and preserving sandbox/global slugs', () => {
    delete (globalThis as { window?: unknown }).window

    expect(getVisitorPortalUrl('zh', 'default')).toBe('/?lang=zh')
    expect(getVisitorPortalUrl('zh', 'sandbox-a1b2c3')).toBe('/?workspace=sandbox-a1b2c3&lang=zh')
    expect(getDeskPortalUrl('en', 'global-flagship')).toBe('/desk?workspace=global-flagship&lang=en')
    expect(getVisitorEmbedUrl('zh', 'sandbox-a1b2c3')).toContain('/embed?workspace=sandbox-a1b2c3&lang=zh')
  })

  it('cross-links dev ports 5173 <-> 5174 while keeping workspace and locale query params', () => {
    ;(globalThis as { window: unknown }).window = {
      location: {
        protocol: 'http:',
        hostname: '127.0.0.1',
        port: '5174',
        origin: 'http://127.0.0.1:5174',
      },
    }
    expect(getVisitorPortalUrl('zh', 'sandbox-99')).toBe('http://127.0.0.1:5173/?workspace=sandbox-99&lang=zh')
    expect(getVisitorEmbedUrl('en', 'global-flagship')).toBe(
      'http://127.0.0.1:5173/embed?workspace=global-flagship&lang=en',
    )

    ;(globalThis as { window: unknown }).window = {
      location: {
        protocol: 'http:',
        hostname: '127.0.0.1',
        port: '5173',
        origin: 'http://127.0.0.1:5173',
      },
    }
    expect(getDeskPortalUrl('en', 'sandbox-99')).toBe('http://127.0.0.1:5174/desk?workspace=sandbox-99&lang=en')
  })

  it('keeps root path "/" directly rendered without Navigate redirect stripping query params', () => {
    const appSource = readFileSync(path.resolve(import.meta.dirname, '../App.tsx'), 'utf8')
    expect(appSource).not.toMatch(/<Route\s+path=["']\/["']\s+element=\{\s*<Navigate/)
    expect(appSource).not.toContain('to="/chat"')
    expect(getVisitorPortalUrl('zh', 'sandbox-a1b2c3')).toBe('/?workspace=sandbox-a1b2c3&lang=zh')
  })
})

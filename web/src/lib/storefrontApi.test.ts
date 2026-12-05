import { beforeEach, describe, expect, it } from 'vitest'
import {
  clearStoredSession,
  loadStoredGuestId,
  loadStoredSession,
  saveStoredGuestId,
  saveStoredSession,
} from './storefrontApi'
import type { StorefrontSession } from './storefrontTypes'

class MemoryStorage {
  private readonly store = new Map<string, string>()

  getItem(key: string): string | null {
    return this.store.get(key) ?? null
  }

  setItem(key: string, value: string): void {
    this.store.set(key, value)
  }

  removeItem(key: string): void {
    this.store.delete(key)
  }

  clear(): void {
    this.store.clear()
  }
}

function makeSession(externalId: string, token: string, expiresAt?: string): StorefrontSession {
  return {
    mode: 'customer',
    token,
    expires_at: expiresAt ?? new Date(Date.now() + 60 * 60 * 1000).toISOString(),
    visitor: {
      kind: 'visitor',
      workspace_id: 'ws-test-1',
      subject_id: `vis-${externalId}`,
      external_id: externalId,
      name: `User ${externalId}`,
    },
  }
}

describe('storefrontApi session isolation', () => {
  const storage = new MemoryStorage()

  beforeEach(() => {
    storage.clear()
    ;(globalThis as unknown as { localStorage: MemoryStorage }).localStorage = storage
  })

  it('isolates JWT sessions per workspace slug and prevents cross-workspace bleed', () => {
    saveStoredSession(makeSession('buyer-default', 'tok-default'), 'default')
    saveStoredSession(makeSession('friend_ab12', 'tok-sandbox'), 'sandbox-abc123')

    expect(storage.getItem('vera:storefront:session:v2:default')).toContain('tok-default')
    expect(storage.getItem('vera:storefront:session:v2:sandbox-abc123')).toContain('tok-sandbox')

    expect(loadStoredSession('default')?.visitor.external_id).toBe('buyer-default')
    expect(loadStoredSession('sandbox-abc123')?.visitor.external_id).toBe('friend_ab12')
    expect(loadStoredSession('sandbox-other')).toBeNull()

    clearStoredSession('default')
    expect(loadStoredSession('default')).toBeNull()
    expect(loadStoredSession('sandbox-abc123')?.token).toBe('tok-sandbox')
  })

  it('evicts expired or nearly-expired sessions automatically', () => {
    const soonExpired = new Date(Date.now() + 10_000).toISOString()
    saveStoredSession(makeSession('expiring', 'tok-exp'), 'default')
    saveStoredSession(makeSession('expiring-now', 'tok-soon', soonExpired), 'sandbox-exp')

    expect(loadStoredSession('sandbox-exp')).toBeNull()
    expect(storage.getItem('vera:storefront:session:v2:sandbox-exp')).toBeNull()
    expect(loadStoredSession('default')?.token).toBe('tok-exp')
  })

  it('persists guest ID without writing blank values', () => {
    expect(loadStoredGuestId()).toBe('')
    saveStoredGuestId('')
    expect(loadStoredGuestId()).toBe('')
    saveStoredGuestId('guest-xyz-999')
    expect(loadStoredGuestId()).toBe('guest-xyz-999')
  })
})

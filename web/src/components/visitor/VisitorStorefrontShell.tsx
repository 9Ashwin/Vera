import { useState } from 'react'
import {
  Check,
  Copy,
  LogOut,
  MessageCircle,
  Moon,
  Package,
  Store,
  Sun,
  User,
  X,
} from 'lucide-react'
import { useI18n } from '@/i18n'
import { useTheme } from '@/lib/theme'
import { getDeskPortalUrl } from '@/lib/portal'
import type { StorefrontSessionMode } from '@/lib/storefrontTypes'
import { cn } from '@/components/ui'

export type StorefrontViewMode = 'shop' | 'orders'

interface VisitorStorefrontShellProps {
  workspaceSlug: string
  onChangeWorkspaceSlug: (slug: string) => void
  storeDisplayLabel: string
  brandName: string
  brandAccent: string
  viewMode: StorefrontViewMode
  onChangeViewMode: (mode: StorefrontViewMode) => void
  widgetOpen: boolean
  onSetWidgetOpen: (open: boolean) => void
  sessionMode: StorefrontSessionMode
  customerDisplayName: string
  customerHandle?: string
  orderCount: number
  generatedCreds: { handle: string; password: string } | null
  onDismissGeneratedCreds: () => void
  onOpenAuth: () => void
  onLogout: () => Promise<void>
  onOpenPolicies: () => void
  onOpenWeComKF: () => void
  shopView: React.ReactNode
  ordersView: React.ReactNode
  conversationStage: React.ReactNode
}

export function VisitorStorefrontShell({
  workspaceSlug,
  onChangeWorkspaceSlug,
  storeDisplayLabel,
  brandName,
  brandAccent,
  viewMode,
  onChangeViewMode,
  widgetOpen,
  onSetWidgetOpen,
  sessionMode,
  customerDisplayName,
  customerHandle,
  orderCount,
  generatedCreds,
  onDismissGeneratedCreds,
  onOpenAuth,
  onLogout,
  onOpenPolicies,
  onOpenWeComKF,
  shopView,
  ordersView,
  conversationStage,
}: VisitorStorefrontShellProps) {
  const { locale, setLocale, t } = useI18n()
  const { theme, toggleTheme } = useTheme()
  const [copiedCreds, setCopiedCreds] = useState(false)
  const isAuthenticated = sessionMode !== 'guest'

  const copyCreds = async () => {
    if (!generatedCreds) return
    try {
      await navigator.clipboard.writeText(
        `${t('storefront.fieldHandle')}: ${generatedCreds.handle} / ${t('storefront.fieldPassword')}: ${generatedCreds.password}`,
      )
      setCopiedCreds(true)
      window.setTimeout(() => setCopiedCreds(false), 1800)
    } catch {
      // ignore
    }
  }

  const navItems: Array<{ id: StorefrontViewMode; label: string; icon: React.ReactNode }> = [
    { id: 'shop', label: t('storefront.navShop'), icon: <Store className="h-3.5 w-3.5" /> },
    {
      id: 'orders',
      label:
        isAuthenticated && orderCount > 0
          ? `${t('storefront.navOrders')} · ${orderCount}`
          : t('storefront.navOrders'),
      icon: <Package className="h-3.5 w-3.5" />,
    },
  ]

  return (
    <div className="flex min-h-dvh w-full flex-col overflow-x-clip bg-[var(--background)] text-[var(--foreground)]">
      {/* Compact Single-Line 56px Topbar */}
      <header className="surface-glass sticky top-0 z-30 flex h-[56px] shrink-0 items-center justify-between gap-2 border-b border-[var(--border)] px-3 sm:px-6">
        {/* Left: Brand Wordmark */}
        <div className="flex min-w-0 items-center gap-2.5">
          <button
            type="button"
            onClick={() => onChangeViewMode('shop')}
            className="flex min-w-0 cursor-pointer items-center gap-2 text-left"
          >
            <img src="/icons/vera-icon.png" alt="Vera" className="h-7 w-7 shrink-0 object-contain" />
            <span className="truncate text-[16px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
              Vera Studio
            </span>
          </button>
          {workspaceSlug?.startsWith('sandbox-') && (
            <span className="hidden rounded-full border border-[var(--border)] bg-[var(--secondary)] px-2.5 py-0.5 text-[11px] font-medium text-[var(--secondary-foreground)] md:inline-block">
              {t('storefront.sandboxBadge', { slug: workspaceSlug })}
            </span>
          )}
        </div>

        {/* Center: Pure 2-Tab Storefront Switcher (Desktop) */}
        <div
          role="tablist"
          aria-label={t('visitor.demoSubtitle')}
          className="hidden shrink-0 items-center rounded-lg border border-[var(--border)] bg-[var(--accent)] p-0.5 sm:inline-flex"
        >
          {navItems.map((tab) => (
            <button
              key={tab.id}
              type="button"
              role="tab"
              aria-selected={viewMode === tab.id}
              onClick={() => onChangeViewMode(tab.id)}
              className={cn(
                'inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-3.5 text-[13px] font-medium transition-colors tabular-nums',
                viewMode === tab.id
                  ? 'bg-[var(--sidebar-row-selected)] text-[var(--foreground)] shadow-2xs ring-1 ring-[var(--border)]/60'
                  : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
              )}
            >
              {tab.icon}
              <span>{tab.label}</span>
            </button>
          ))}
        </div>

        {/* Right: Customer Auth, Locale Toggle, Theme */}
        <div className="flex shrink-0 items-center gap-1.5">
          {isAuthenticated ? (
            <div className="inline-flex h-8 items-center rounded-lg border border-[var(--input)] bg-[var(--card)]">
              <button
                type="button"
                onClick={onOpenAuth}
                className="inline-flex h-full cursor-pointer items-center gap-1.5 px-2.5 text-[13px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
                title={customerHandle ? `@${customerHandle}` : customerDisplayName}
              >
                <User className="h-3.5 w-3.5 text-[var(--primary)]" />
                <span className="max-w-[96px] truncate">{customerDisplayName}</span>
              </button>
              <button
                type="button"
                onClick={() => void onLogout()}
                aria-label={t('storefront.logoutBtn')}
                title={t('storefront.logoutBtn')}
                className="inline-flex h-full cursor-pointer items-center justify-center border-l border-[var(--border)] px-2 text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
              >
                <LogOut className="h-3.5 w-3.5" />
              </button>
            </div>
          ) : (
            <button
              type="button"
              onClick={onOpenAuth}
              className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--primary)] px-3 text-[13px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105"
            >
              <User className="h-3.5 w-3.5" />
              <span>{t('storefront.signInNavBtn')}</span>
            </button>
          )}

          <button
            type="button"
            onClick={() => {
              const nextEn = workspaceSlug !== 'global-flagship'
              onChangeWorkspaceSlug(nextEn ? 'global-flagship' : 'default')
              setLocale(nextEn ? 'en' : 'zh')
            }}
            className="inline-flex h-8 cursor-pointer items-center rounded-lg border border-[var(--input)] bg-[var(--card)] px-2.5 text-[13px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
            title={storeDisplayLabel}
          >
            {locale === 'en' ? '中文' : 'EN'}
          </button>

          <button
            type="button"
            onClick={toggleTheme}
            aria-label={t('common.toggleTheme')}
            title={theme === 'dark' ? t('common.themeLight') : t('common.themeDark')}
            className="inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
          >
            {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
          </button>
        </div>
      </header>

      {/* Mobile Compact 2-Tab View Bar */}
      <div className="flex border-b border-[var(--border)] bg-[var(--card)] px-2 py-1.5 sm:hidden">
        <div className="grid w-full grid-cols-2 gap-1">
          {navItems.map((tab) => (
            <button
              key={tab.id}
              type="button"
              onClick={() => onChangeViewMode(tab.id)}
              className={cn(
                'inline-flex h-8 cursor-pointer items-center justify-center gap-1 rounded-md px-2 text-[12.5px] font-medium transition-colors tabular-nums',
                viewMode === tab.id
                  ? 'bg-[var(--accent)] text-[var(--foreground)]'
                  : 'text-[var(--muted-foreground)]',
              )}
            >
              {tab.icon}
              <span className="truncate">{tab.label}</span>
            </button>
          ))}
        </div>
      </div>

      {/* Dismissible Friend Credentials Banner */}
      {generatedCreds && (
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--primary)]/20 bg-[var(--primary)]/8 px-4 py-2 text-[13px] text-[var(--foreground)] sm:px-6">
          <span>
            {t('storefront.generatedCredsBanner', {
              handle: generatedCreds.handle,
              password: generatedCreds.password,
            })}
          </span>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => void copyCreds()}
              className="inline-flex cursor-pointer items-center gap-1 rounded-md border border-[var(--input)] bg-[var(--card)] px-2 py-0.5 text-[12.5px] font-medium hover:bg-[var(--accent)]"
            >
              {copiedCreds ? <Check className="h-3 w-3 text-[var(--success)]" /> : <Copy className="h-3 w-3" />}
              {copiedCreds ? t('visitor.copied') : t('storefront.copyCredsBtn')}
            </button>
            <button
              type="button"
              onClick={onDismissGeneratedCreds}
              aria-label={t('common.close')}
              className="cursor-pointer rounded p-0.5 text-[var(--muted-foreground)] hover:text-[var(--foreground)]"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      )}

      {/* Storefront Content & Minimal Clear-of-Dock Footer */}
      <main className="relative flex flex-1 flex-col bg-[var(--background)]">
        <div className="flex-1">{viewMode === 'shop' ? shopView : ordersView}</div>

        <footer className="border-t border-[var(--border)] bg-[var(--background)] px-4 pb-12 pt-5 sm:px-6">
          <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3 pr-24 text-[12.5px] text-[var(--muted-foreground)] sm:pr-28">
            <span>Vera Studio · {storeDisplayLabel}</span>
            <div className="flex flex-wrap items-center gap-4">
              <button
                type="button"
                onClick={onOpenPolicies}
                className="cursor-pointer transition-colors hover:text-[var(--foreground)]"
              >
                {t('storefront.policiesFooterBtn')}
              </button>
              <a
                href={getDeskPortalUrl(locale, workspaceSlug)}
                className="transition-colors hover:text-[var(--foreground)]"
              >
                {t('nav.switchToDesk')}
              </a>
            </div>
          </div>
        </footer>

        {/* Bottom-Right Unified Vertical Support Dock + Floating Live Widget */}
        <div className="fixed right-4 bottom-4 z-40 flex flex-col items-end gap-3 sm:right-6 sm:bottom-6">
          {widgetOpen && (
            <div className="flex h-[min(540px,calc(100dvh-12rem))] w-[min(404px,calc(100vw-2rem))] flex-col overflow-hidden rounded-2xl border border-[var(--border)] bg-[var(--card)] shadow-[0_24px_60px_-16px_rgba(15,23,42,0.22)] sm:h-[min(580px,calc(100dvh-9.5rem))] dark:shadow-[0_24px_60px_-16px_rgba(0,0,0,0.55)]">
              {conversationStage}
            </div>
          )}

          {widgetOpen ? (
            <button
              type="button"
              onClick={() => onSetWidgetOpen(false)}
              className="flex h-11 w-11 cursor-pointer items-center justify-center rounded-full shadow-lg transition-transform duration-150 hover:scale-105 active:scale-95"
              style={{ backgroundColor: brandAccent, color: '#FFFFFF' }}
              title={t('visitor.widgetCloseTitle')}
              aria-label={t('visitor.widgetCloseTitle')}
            >
              <X className="h-5 w-5" />
            </button>
          ) : (
            <div className="flex w-[58px] flex-col overflow-hidden rounded-2xl border border-[var(--border)] bg-[var(--card)] shadow-[0_12px_32px_-8px_rgba(15,23,42,0.16)] dark:shadow-[0_12px_32px_-8px_rgba(0,0,0,0.5)]">
              <button
                type="button"
                onClick={() => onSetWidgetOpen(true)}
                title={t('visitor.widgetOpenTitle')}
                aria-label={t('visitor.widgetOpenTitle')}
                className="flex cursor-pointer flex-col items-center justify-center gap-1 px-1 py-2.5 text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
              >
                <img src="/icons/vera-icon.png" alt={brandName} className="h-6 w-6 object-contain" />
                <span className="text-[11px] font-medium leading-none">{t('storefront.dockOnlineLabel')}</span>
              </button>
              <div className="h-px bg-[var(--border)]" />
              <button
                type="button"
                onClick={onOpenWeComKF}
                title={t('storefront.wecomBtn')}
                aria-label={t('storefront.wecomBtn')}
                className="flex cursor-pointer flex-col items-center justify-center gap-1 px-1 py-2.5 text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
              >
                <MessageCircle className="h-5 w-5 text-[var(--success)]" />
                <span className="text-[11px] font-medium leading-none">{t('storefront.dockWecomLabel')}</span>
              </button>
            </div>
          )}
        </div>
      </main>
    </div>
  )
}

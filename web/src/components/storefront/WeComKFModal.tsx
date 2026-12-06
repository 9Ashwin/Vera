import { useEffect, useState } from 'react'
import { Check, Copy, ExternalLink, MessageCircle, X } from 'lucide-react'
import { useI18n } from '@/i18n'

interface WeComKFModalProps {
  open: boolean
  wecomKfUrl: string
  contextText?: string
  onClose: () => void
}

export function WeComKFModal({ open, wecomKfUrl, contextText, onClose }: WeComKFModalProps) {
  const { t } = useI18n()
  const [qrState, setQrState] = useState<{ url: string; dataUrl: string } | null>(null)
  const [copied, setCopied] = useState(false)

  useEffect(() => {
    if (!open || !wecomKfUrl) return
    let active = true
    void import('qrcode')
      .then((mod) => {
        const qr = mod.default ?? mod
        return qr.toDataURL(wecomKfUrl, {
          width: 240,
          margin: 1,
          color: { dark: '#18181b', light: '#ffffff' },
        })
      })
      .then((dataUrl) => {
        if (active) setQrState({ url: wecomKfUrl, dataUrl })
      })
      .catch(() => {
        if (active) setQrState(null)
      })
    return () => {
      active = false
    }
  }, [open, wecomKfUrl])

  if (!open) return null

  const qrDataUrl = qrState?.url === wecomKfUrl ? qrState.dataUrl : ''

  const copyContext = async () => {
    if (!contextText) return
    try {
      await navigator.clipboard.writeText(contextText)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1800)
    } catch {
      // ignore clipboard errors
    }
  }

  return (
    <div
      className="vera-backdrop fixed inset-0 z-50 flex items-end justify-center p-0 sm:items-center sm:p-4"
      onClick={onClose}
    >
      <div
        className="vera-glass-dialog w-full max-w-sm rounded-t-2xl p-6 sm:rounded-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-start justify-between gap-3">
          <div className="flex items-center gap-2.5">
            <span className="inline-flex h-8 w-8 items-center justify-center rounded-lg bg-[var(--success-surface)] text-[var(--success-foreground)]">
              <MessageCircle className="h-4 w-4" />
            </span>
            <div>
              <h2 className="text-[17px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
                {t('storefront.wecomTitle')}
              </h2>
              <p className="text-[13px] text-[var(--muted-foreground)]">{t('storefront.wecomSubtitle')}</p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label={t('common.close')}
            className="inline-flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {wecomKfUrl ? (
          <div className="mt-5 flex flex-col items-center text-center">
            <div className="rounded-xl border border-[var(--border)] bg-white p-3">
              {qrDataUrl ? (
                <img
                  src={qrDataUrl}
                  alt={t('storefront.wecomQrAlt')}
                  className="h-48 w-48 object-contain"
                />
              ) : (
                <div className="flex h-48 w-48 items-center justify-center text-[13px] text-zinc-500">
                  ...
                </div>
              )}
            </div>

            <p className="mt-3 text-[13px] text-[var(--muted-foreground)]">
              {t('storefront.wecomScanHint')}
            </p>

            {contextText && (
              <div className="mt-4 w-full rounded-xl border border-[var(--border)] bg-[var(--card)] p-3 text-left">
                <div className="flex items-center justify-between gap-2 text-[12px] text-[var(--muted-foreground)]">
                  <span>{t('storefront.wecomContextLabel')}</span>
                  <button
                    type="button"
                    onClick={() => void copyContext()}
                    className="inline-flex cursor-pointer items-center gap-1 font-medium text-[var(--primary)] hover:opacity-80"
                  >
                    {copied ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
                    {copied ? t('visitor.copied') : t('storefront.wecomCopyContext')}
                  </button>
                </div>
                <p className="mt-1 select-all text-[13px] font-medium text-[var(--foreground)]">
                  {contextText}
                </p>
              </div>
            )}

            <a
              href={wecomKfUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="mt-5 inline-flex h-10 w-full items-center justify-center gap-1.5 rounded-lg bg-[var(--primary)] px-4 text-[13.5px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105"
            >
              <span>{t('storefront.wecomOpenDirect')}</span>
              <ExternalLink className="h-3.5 w-3.5" />
            </a>
          </div>
        ) : (
          <div className="mt-5 rounded-xl border border-[var(--border)] bg-[var(--card)] p-4 text-[13.5px] text-[var(--muted-foreground)]">
            {t('storefront.wecomUnconfigured')}
          </div>
        )}
      </div>
    </div>
  )
}

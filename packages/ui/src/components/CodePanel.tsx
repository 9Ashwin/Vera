import { cn } from '../cn'
import { CopyButton } from './Button'

export function CodePanel({
  code,
  title,
  language,
  copyLabel = 'Copy',
  copiedLabel = 'Copied',
  className,
}: {
  code: string
  title?: string
  language?: string
  copyLabel?: string
  copiedLabel?: string
  className?: string
}) {
  return (
    <div
      className={cn(
        'overflow-hidden rounded-xl border border-[var(--border)] bg-zinc-950 text-zinc-100',
        className,
      )}
    >
      <div className="flex items-center justify-between border-b border-zinc-800 px-3 py-1.5">
        <span className="font-mono text-[10px] text-zinc-400">
          {title || language || 'code'}
        </span>
        <CopyButton
          value={code}
          copyLabel={copyLabel}
          copiedLabel={copiedLabel}
          className="h-6 border-zinc-800 bg-zinc-900 text-[10px] text-zinc-300 hover:bg-zinc-800 hover:text-white"
        />
      </div>
      <pre className="overflow-x-auto p-3 font-mono text-[11px] leading-relaxed text-zinc-200">
        <code>{code}</code>
      </pre>
    </div>
  )
}

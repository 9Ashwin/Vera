import {
  forwardRef,
  useState,
  type InputHTMLAttributes,
  type ReactNode,
  type SelectHTMLAttributes,
  type TextareaHTMLAttributes,
} from 'react'
import { cn } from '../cn'

const BASE_CONTROL =
  'w-full rounded-[var(--vera-control-radius)] border border-zinc-200/90 bg-white text-xs text-zinc-900 placeholder:text-zinc-400 transition-colors focus:border-zinc-400 focus:outline-none focus:ring-2 focus:ring-zinc-900/5 disabled:cursor-not-allowed disabled:bg-zinc-50 disabled:text-zinc-400'

export const Input = forwardRef<
  HTMLInputElement,
  InputHTMLAttributes<HTMLInputElement> & { error?: boolean }
>(function Input({ className, error, ...props }, ref) {
  return (
    <input
      ref={ref}
      {...props}
      className={cn(
        BASE_CONTROL,
        'h-8 px-2.5',
        error && 'border-rose-400 focus:border-rose-500 focus:ring-rose-500/10',
        className,
      )}
    />
  )
})

export function SearchInput({
  value,
  onChange,
  placeholder,
  icon,
  onClear,
  className,
}: {
  value: string
  onChange: (value: string) => void
  placeholder?: string
  icon?: ReactNode
  onClear?: () => void
  className?: string
}) {
  return (
    <div className={cn('relative flex items-center', className)}>
      {icon && (
        <span className="pointer-events-none absolute left-2.5 text-zinc-400">{icon}</span>
      )}
      <input
        type="search"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder}
        className={cn(
          BASE_CONTROL,
          'h-8 pr-7',
          icon ? 'pl-8' : 'pl-2.5',
        )}
      />
      {value && (
        <button
          type="button"
          onClick={() => {
            onChange('')
            onClear?.()
          }}
          aria-label="Clear"
          className="absolute right-2 rounded p-0.5 text-[11px] text-zinc-400 hover:bg-zinc-100 hover:text-zinc-700"
        >
          ✕
        </button>
      )}
    </div>
  )
}

export const Textarea = forwardRef<
  HTMLTextAreaElement,
  TextareaHTMLAttributes<HTMLTextAreaElement> & { error?: boolean }
>(function Textarea({ className, error, ...props }, ref) {
  return (
    <textarea
      ref={ref}
      {...props}
      className={cn(
        BASE_CONTROL,
        'min-h-[72px] px-2.5 py-2 leading-relaxed',
        error && 'border-rose-400 focus:border-rose-500 focus:ring-rose-500/10',
        className,
      )}
    />
  )
})

export const NativeSelect = forwardRef<
  HTMLSelectElement,
  SelectHTMLAttributes<HTMLSelectElement> & { error?: boolean }
>(function NativeSelect({ className, error, ...props }, ref) {
  return (
    <select
      ref={ref}
      {...props}
      className={cn(
        BASE_CONTROL,
        'h-8 px-2.5 pr-7',
        error && 'border-rose-400 focus:border-rose-500 focus:ring-rose-500/10',
        className,
      )}
    />
  )
})

export function TagsInput({
  value,
  onChange,
  placeholder = 'Press Enter to add...',
  className,
}: {
  value: string[]
  onChange: (next: string[]) => void
  placeholder?: string
  className?: string
}) {
  const [draft, setDraft] = useState('')

  function commitTag() {
    const t = draft.trim()
    if (!t || value.includes(t)) {
      setDraft('')
      return
    }
    onChange([...value, t])
    setDraft('')
  }

  return (
    <div
      className={cn(
        'flex min-h-8 flex-wrap items-center gap-1.5 rounded-[var(--vera-control-radius)] border border-zinc-200/90 bg-white px-2 py-1 focus-within:border-zinc-400 focus-within:ring-2 focus-within:ring-zinc-900/5',
        className,
      )}
    >
      {value.map((tag) => (
        <span
          key={tag}
          className="inline-flex items-center gap-1 rounded-md bg-zinc-100 px-1.5 py-0.5 text-[11px] font-medium text-zinc-700"
        >
          <span>{tag}</span>
          <button
            type="button"
            onClick={() => onChange(value.filter((v) => v !== tag))}
            aria-label={`Remove ${tag}`}
            className="text-zinc-400 hover:text-zinc-800"
          >
            ×
          </button>
        </span>
      ))}
      <input
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Enter' || e.key === ',') {
            e.preventDefault()
            commitTag()
          } else if (e.key === 'Backspace' && !draft && value.length > 0) {
            onChange(value.slice(0, -1))
          }
        }}
        onBlur={commitTag}
        placeholder={value.length === 0 ? placeholder : ''}
        className="min-w-[80px] flex-1 bg-transparent text-xs text-zinc-900 placeholder:text-zinc-400 focus:outline-none"
      />
    </div>
  )
}

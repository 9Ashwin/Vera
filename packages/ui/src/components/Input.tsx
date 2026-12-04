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
  'w-full rounded-[var(--vera-control-radius)] border border-[var(--input)] bg-[var(--card)] text-[13px] text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] transition-[border-color,box-shadow,background-color] duration-150 ease-out focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20 disabled:cursor-not-allowed disabled:bg-[var(--muted)] disabled:text-[var(--muted-foreground)]'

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
        error && 'border-[var(--error)] focus:border-[var(--error)] focus:ring-[var(--error)]/20',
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
        <span className="pointer-events-none absolute left-2.5 text-[var(--muted-foreground)]">{icon}</span>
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
          className="absolute right-2 cursor-pointer rounded p-0.5 text-[12px] text-[var(--muted-foreground)] transition-colors duration-150 hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
        >
          ×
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
        'min-h-[76px] px-3 py-2 leading-relaxed',
        error && 'border-[var(--error)] focus:border-[var(--error)] focus:ring-[var(--error)]/20',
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
        error && 'border-[var(--error)] focus:border-[var(--error)] focus:ring-[var(--error)]/20',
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
        'flex min-h-8 flex-wrap items-center gap-1.5 rounded-[var(--vera-control-radius)] border border-[var(--input)] bg-[var(--card)] px-2.5 py-1 transition-[border-color,box-shadow] duration-150 focus-within:border-[var(--ring)] focus-within:ring-2 focus-within:ring-[var(--ring)]/20',
        className,
      )}
    >
      {value.map((tag) => (
        <span
          key={tag}
          className="inline-flex items-center gap-1 rounded-md bg-[var(--accent)] px-2 py-0.5 text-[12px] font-medium text-[var(--foreground)]"
        >
          <span>{tag}</span>
          <button
            type="button"
            onClick={() => onChange(value.filter((v) => v !== tag))}
            aria-label={`Remove ${tag}`}
            className="cursor-pointer text-[var(--muted-foreground)] transition-colors duration-150 hover:text-[var(--foreground)]"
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
        className="min-w-[80px] flex-1 bg-transparent text-[13px] text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:outline-none"
      />
    </div>
  )
}

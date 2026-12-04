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
  'w-full rounded-[var(--vera-control-radius)] border border-[var(--vera-border-control)] bg-white text-[13px] text-[#101B1E] placeholder:text-[#64767E] transition-[border-color,box-shadow,background-color] duration-150 ease-out focus:border-[#0D6E6E] focus:outline-none focus:ring-2 focus:ring-[#0D6E6E]/15 disabled:cursor-not-allowed disabled:bg-[#EEF1F4] disabled:text-[#64767E]'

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
        'h-9 px-3',
        error && 'border-[#C82838] focus:border-[#C82838] focus:ring-[#C82838]/15',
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
        <span className="pointer-events-none absolute left-3 text-[#64767E]">{icon}</span>
      )}
      <input
        type="search"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder}
        className={cn(
          BASE_CONTROL,
          'h-9 pr-7',
          icon ? 'pl-8.5' : 'pl-3',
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
          className="absolute right-2 cursor-pointer rounded p-0.5 text-[12px] text-[#64767E] transition-colors duration-150 hover:bg-[#EEF1F4] hover:text-[#101B1E]"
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
        error && 'border-[#C82838] focus:border-[#C82838] focus:ring-[#C82838]/15',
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
        'h-9 px-3 pr-7',
        error && 'border-[#C82838] focus:border-[#C82838] focus:ring-[#C82838]/15',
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
        'flex min-h-9 flex-wrap items-center gap-1.5 rounded-[var(--vera-control-radius)] border border-[var(--vera-border-control)] bg-white px-2.5 py-1 transition-[border-color,box-shadow] duration-150 focus-within:border-[#0D6E6E] focus-within:ring-2 focus-within:ring-[#0D6E6E]/15',
        className,
      )}
    >
      {value.map((tag) => (
        <span
          key={tag}
          className="inline-flex items-center gap-1 rounded-md bg-[#EEF1F4] px-2 py-0.5 text-[12px] font-medium text-[#101B1E]"
        >
          <span>{tag}</span>
          <button
            type="button"
            onClick={() => onChange(value.filter((v) => v !== tag))}
            aria-label={`Remove ${tag}`}
            className="cursor-pointer text-[#64767E] transition-colors duration-150 hover:text-[#101B1E]"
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
        className="min-w-[80px] flex-1 bg-transparent text-[13px] text-[#101B1E] placeholder:text-[#64767E] focus:outline-none"
      />
    </div>
  )
}

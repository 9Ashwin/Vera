import { cn } from '../cn'

export function Checkbox({
  checked,
  onCheckedChange,
  label,
  description,
  disabled,
  className,
}: {
  checked: boolean
  onCheckedChange: (checked: boolean) => void
  label?: string
  description?: string
  disabled?: boolean
  className?: string
}) {
  return (
    <label
      className={cn(
        'inline-flex cursor-pointer items-start gap-2 select-none',
        disabled && 'cursor-not-allowed opacity-50',
        className,
      )}
    >
      <button
        type="button"
        role="checkbox"
        aria-checked={checked}
        disabled={disabled}
        onClick={() => onCheckedChange(!checked)}
        className={cn(
          'mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded border text-[10px] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-400/60',
          checked
            ? 'border-[var(--primary)] bg-[var(--primary)] text-[var(--primary-foreground)]'
            : 'border-[var(--input)] bg-[var(--card)] text-transparent hover:border-zinc-400',
        )}
      >
        ✓
      </button>
      {(label || description) && (
        <span className="min-w-0">
          {label && <span className="block text-xs font-medium text-[var(--foreground)]">{label}</span>}
          {description && (
            <span className="block text-[11px] leading-snug text-[var(--muted-foreground)]">{description}</span>
          )}
        </span>
      )}
    </label>
  )
}

export interface RadioOption<T extends string> {
  value: T
  label: string
  description?: string
}

export function RadioGroup<T extends string>({
  options,
  value,
  onChange,
  className,
}: {
  options: RadioOption<T>[]
  value: T
  onChange: (value: T) => void
  className?: string
}) {
  return (
    <div role="radiogroup" className={cn('space-y-2', className)}>
      {options.map((opt) => {
        const selected = opt.value === value
        return (
          <button
            key={opt.value}
            type="button"
            role="radio"
            aria-checked={selected}
            onClick={() => onChange(opt.value)}
            className={cn(
              'flex w-full items-start gap-2.5 rounded-xl border px-3 py-2.5 text-left transition-colors',
              selected
                ? 'border-[var(--primary)] bg-[var(--accent)]'
                : 'border-[var(--border)] bg-[var(--card)] hover:bg-[var(--secondary)]',
            )}
          >
            <span
              className={cn(
                'mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded-full border',
                selected ? 'border-[var(--primary)]' : 'border-[var(--input)]',
              )}
            >
              {selected && <span className="h-2 w-2 rounded-full bg-zinc-900" />}
            </span>
            <span className="min-w-0">
              <span className="block text-xs font-medium text-[var(--foreground)]">{opt.label}</span>
              {opt.description && (
                <span className="mt-0.5 block text-[11px] text-[var(--muted-foreground)]">{opt.description}</span>
              )}
            </span>
          </button>
        )
      })}
    </div>
  )
}

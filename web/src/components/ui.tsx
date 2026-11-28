import { clsx, type ClassValue } from 'clsx'
import { twMerge } from 'tailwind-merge'
import type { ConversationStatus } from '@/lib/types'

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}

const STATUS_META: Record<
  ConversationStatus,
  { label: string; dot: string; pill: string }
> = {
  ai_handling: {
    label: 'AI 接待中',
    dot: 'bg-indigo-600',
    pill: 'bg-indigo-50 text-indigo-700 border-indigo-200/80',
  },
  awaiting_approval: {
    label: '待确认 / 审批',
    dot: 'bg-amber-500',
    pill: 'bg-amber-50 text-amber-800 border-amber-200',
  },
  human_handling: {
    label: '人工处理中',
    dot: 'bg-blue-600',
    pill: 'bg-blue-50 text-blue-800 border-blue-200',
  },
  resolved: {
    label: '已解决',
    dot: 'bg-emerald-600',
    pill: 'bg-emerald-50 text-emerald-800 border-emerald-200',
  },
}

export function StatusBadge({ status }: { status: ConversationStatus }) {
  const meta = STATUS_META[status] ?? STATUS_META.ai_handling
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-medium',
        meta.pill,
      )}
    >
      <span className={cn('h-1.5 w-1.5 rounded-full', meta.dot)} />
      {meta.label}
    </span>
  )
}

export function formatTime(iso?: string) {
  if (!iso) return ''
  const d = new Date(iso)
  return d.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' })
}

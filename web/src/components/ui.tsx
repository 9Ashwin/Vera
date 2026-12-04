import { cn, formatTime } from '@vera/ui'
import type { ConversationStatus } from '@/lib/types'

export { cn, formatTime }

const STATUS_META: Record<
  ConversationStatus,
  { label: string; dot: string; text: string }
> = {
  ai_handling: {
    label: 'AI 接待中',
    dot: 'bg-emerald-500',
    text: 'text-[#475569]',
  },
  awaiting_approval: {
    label: '待审批',
    dot: 'bg-amber-500',
    text: 'text-amber-700',
  },
  human_handling: {
    label: '人工处理中',
    dot: 'bg-[#2563EB]',
    text: 'text-[#1D4ED8]',
  },
  resolved: {
    label: '已解决',
    dot: 'bg-emerald-500',
    text: 'text-emerald-700',
  },
}

export function StatusBadge({ status }: { status: ConversationStatus }) {
  const meta = STATUS_META[status] ?? STATUS_META.ai_handling
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1.5 text-[12px] font-medium',
        meta.text,
      )}
    >
      <span className={cn('h-1.5 w-1.5 rounded-full', meta.dot)} />
      {meta.label}
    </span>
  )
}

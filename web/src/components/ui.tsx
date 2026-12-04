import { cn, formatTime } from '@vera/ui'
import type { ConversationStatus } from '@/lib/types'

export { cn, formatTime }

const STATUS_META: Record<
  ConversationStatus,
  { label: string; dot: string; pill: string }
> = {
  ai_handling: {
    label: 'AI 接待中',
    dot: 'bg-[#0F7B55]',
    pill: 'bg-[#EEF1F4] text-[#4A5A60] border-[rgba(16,27,30,0.12)]',
  },
  awaiting_approval: {
    label: '待审批',
    dot: 'bg-[#B45309]',
    pill: 'bg-amber-50 text-[#B45309] border-amber-200/80',
  },
  human_handling: {
    label: '人工处理中',
    dot: 'bg-[#1D5FA7]',
    pill: 'bg-sky-50 text-[#1D5FA7] border-sky-200/80',
  },
  resolved: {
    label: '已解决',
    dot: 'bg-[#0F7B55]',
    pill: 'bg-emerald-50 text-[#0F7B55] border-emerald-200/80',
  },
}

export function StatusBadge({ status }: { status: ConversationStatus }) {
  const meta = STATUS_META[status] ?? STATUS_META.ai_handling
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-[11px] font-medium',
        meta.pill,
      )}
    >
      <span className={cn('h-1.5 w-1.5 rounded-full', meta.dot)} />
      {meta.label}
    </span>
  )
}

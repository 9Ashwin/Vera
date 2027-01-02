import { cn } from '../cn'

export interface PresetAvatar {
  id: string
  label: string
  image: string
  bg: string
  fg: string
  kind: 'bot' | 'agent'
  glyph: string
}

export const PRESET_AVATARS: PresetAvatar[] = [
  {
    id: 'preset:bot-indigo',
    label: 'Indigo Starlight',
    image: '/avatars/bot-indigo.jpg',
    bg: 'linear-gradient(135deg,#4F46E5,#7C3AED)',
    fg: '#FFFFFF',
    kind: 'bot',
    glyph: '✦',
  },
  {
    id: 'preset:bot-obsidian',
    label: 'Obsidian AI',
    image: '/avatars/bot-obsidian.jpg',
    bg: 'linear-gradient(135deg,#18181B,#3F3F46)',
    fg: '#A5B4FC',
    kind: 'bot',
    glyph: '◈',
  },
  {
    id: 'preset:bot-aurora',
    label: 'Aurora AI',
    image: '/avatars/bot-aurora.jpg',
    bg: 'linear-gradient(135deg,#0EA5E9,#6366F1)',
    fg: '#FFFFFF',
    kind: 'bot',
    glyph: '✺',
  },
  {
    id: 'preset:agent-luna',
    label: 'Agent Luna',
    image: '/avatars/agent-luna.jpg',
    bg: 'linear-gradient(135deg,#EC4899,#8B5CF6)',
    fg: '#FFFFFF',
    kind: 'agent',
    glyph: 'L',
  },
  {
    id: 'preset:agent-alex',
    label: 'Agent Alex',
    image: '/avatars/agent-alex.jpg',
    bg: 'linear-gradient(135deg,#4355E8,#6366F1)',
    fg: '#FFFFFF',
    kind: 'agent',
    glyph: 'A',
  },
  {
    id: 'preset:agent-mira',
    label: 'Agent Mira',
    image: '/avatars/agent-mira.jpg',
    bg: 'linear-gradient(135deg,#F59E0B,#EF4444)',
    fg: '#FFFFFF',
    kind: 'agent',
    glyph: 'M',
  },
  {
    id: 'preset:agent-kai',
    label: 'Agent Kai',
    image: '/avatars/agent-kai.jpg',
    bg: 'linear-gradient(135deg,#10B981,#0284C7)',
    fg: '#FFFFFF',
    kind: 'agent',
    glyph: 'K',
  },
]

const MONOGRAM_COLORS = [
  'bg-[var(--accent)] text-[var(--foreground)] border border-[var(--border)]',
  'bg-[var(--accent)] text-[var(--foreground)] border border-[var(--border)]',
  'bg-[var(--accent)] text-[var(--foreground)] border border-[var(--border)]',
  'bg-[var(--accent)] text-[var(--foreground)] border border-[var(--border)]',
]

function colorForName(name: string): string {
  let hash = 0
  for (let i = 0; i < name.length; i++) {
    hash = (hash * 31 + name.charCodeAt(i)) >>> 0
  }
  return MONOGRAM_COLORS[hash % MONOGRAM_COLORS.length]
}

export function UserAvatar({
  src,
  name = '',
  size = 'md',
  status,
  className,
}: {
  src?: string | null
  name?: string
  size?: 'xs' | 'sm' | 'md' | 'lg'
  status?: 'online' | 'busy' | 'away'
  className?: string
}) {
  const dim =
    size === 'xs'
      ? 'h-6 w-6 text-[10px]'
      : size === 'sm'
        ? 'h-7 w-7 text-[11px]'
        : size === 'lg'
          ? 'h-11 w-11 text-sm'
          : 'h-9 w-9 text-xs'

  const dotColor =
    status === 'online'
      ? 'bg-[var(--success)]'
      : status === 'busy'
        ? 'bg-[var(--warning)]'
        : status === 'away'
          ? 'bg-[var(--muted-foreground)]'
          : ''

  const preset = src ? PRESET_AVATARS.find((p) => p.id === src) : undefined
  const isImageURL =
    src && (src.startsWith('/') || src.startsWith('http://') || src.startsWith('https://'))
  const resolvedImage = isImageURL ? src : preset?.image
  const initial = (name.trim()[0] || 'G').toUpperCase()

  return (
    <div className={cn('relative inline-flex shrink-0 items-center justify-center', className)}>
      {resolvedImage ? (
        <img
          src={resolvedImage}
          alt={preset?.label || name || 'avatar'}
          className={cn(dim, 'rounded-full object-cover ring-1 ring-black/6')}
        />
      ) : (
        <div
          className={cn(
            dim,
            colorForName(name || 'guest'),
            'flex items-center justify-center rounded-full font-medium ring-1 ring-black/6',
          )}
        >
          <span>{initial}</span>
        </div>
      )}
      {status && (
        <span
          className={cn(
            'absolute right-0 bottom-0 h-2.5 w-2.5 rounded-full ring-2 ring-white',
            dotColor,
          )}
        />
      )}
    </div>
  )
}

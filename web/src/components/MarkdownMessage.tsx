import Markdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { cn } from '@/components/ui'

export function MarkdownBody({ content, inverted = false }: { content: string; inverted?: boolean }) {
  return (
    <div
      className={cn(
        'text-[14px] leading-[1.7] text-[var(--foreground)] [&>*:first-child]:mt-0 [&>*:last-child]:mb-0',
        '[&_p]:my-2 [&_ul]:my-2 [&_ul]:list-disc [&_ul]:pl-5 [&_ol]:my-2 [&_ol]:list-decimal [&_ol]:pl-5 [&_li]:my-0.5',
        '[&_h1]:mt-3.5 [&_h1]:mb-1.5 [&_h1]:text-[15px] [&_h1]:font-semibold',
        '[&_h2]:mt-3 [&_h2]:mb-1 [&_h2]:text-sm [&_h2]:font-semibold',
        '[&_h3]:mt-2.5 [&_h3]:mb-1 [&_h3]:text-sm [&_h3]:font-medium',
        '[&_strong]:font-semibold',
        '[&_table]:my-2.5 [&_table]:w-full [&_table]:border-collapse [&_table]:overflow-hidden [&_table]:rounded-lg [&_table]:text-xs',
        '[&_th]:border [&_th]:border-[var(--border)] [&_th]:bg-[var(--secondary)] [&_th]:px-2.5 [&_th]:py-1.5 [&_th]:text-left [&_th]:font-medium [&_th]:text-[var(--muted-foreground)]',
        '[&_td]:border [&_td]:border-[var(--border)] [&_td]:px-2.5 [&_td]:py-1.5',
        inverted
          ? 'text-white [&_code]:rounded [&_code]:bg-white/15 [&_code]:px-1.5 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-xs'
          : '[&_code]:rounded [&_code]:bg-[var(--code-background)] [&_code]:px-1.5 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-xs [&_code]:text-[var(--foreground)]',
        '[&_pre]:my-2.5 [&_pre]:overflow-x-auto [&_pre]:rounded-xl [&_pre]:border [&_pre]:border-[var(--border)] [&_pre]:bg-[var(--code-block-bg)] [&_pre]:p-3.5 [&_pre]:text-[var(--code-block-fg)] [&_pre_code]:bg-transparent [&_pre_code]:p-0 [&_pre_code]:text-[var(--code-block-fg)]',
      )}
    >
      <Markdown remarkPlugins={[remarkGfm]}>{content}</Markdown>
    </div>
  )
}

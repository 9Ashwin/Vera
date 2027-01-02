import { Terminal } from 'lucide-react'
import { useI18n } from '@/i18n'
import { formatToolLabel } from '@/lib/labels'
import type { A2AAgentCard, ADKAppInfoResponse } from '@/lib/types'
import {
  CopyButton,
  EmptyState,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
} from '@vera/ui'

interface DeclaredToolRow {
  agentName: string
  toolName: string
  description: string
  paramCount: number
}

interface A2AEndpointRow {
  url: string
  binding: string
  version?: string
}

interface RuntimeAdkTabProps {
  adkError: string | null
  adkApps: string[]
  adkAppInfo: ADKAppInfoResponse | null
  agentCard: A2AAgentCard | null
  cardUrl: string
  a2aEndpoints: A2AEndpointRow[]
  declaredTools: DeclaredToolRow[]
  cliCommand: string
}

export function RuntimeAdkTab({
  adkError,
  adkApps,
  adkAppInfo,
  agentCard,
  cardUrl,
  a2aEndpoints,
  declaredTools,
  cliCommand,
}: RuntimeAdkTabProps) {
  const { locale, t } = useI18n()

  return (
    <>
      {adkError && (
        <div
          role="alert"
          className="rounded-xl border border-[var(--error-border)] bg-[var(--error-surface)] px-4 py-3 text-[13px] text-[var(--error-foreground)]"
        >
          {adkError}
        </div>
      )}

      <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
        <section className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-5">
          <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
            {t('runtime.adk.registryHeading')}
          </h2>

          <dl className="mt-4 divide-y divide-[var(--border)] text-[13px]">
            <div className="flex items-center justify-between gap-4 py-2.5">
              <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldRegisteredApps')}</dt>
              <dd className="font-medium text-[var(--foreground)]">
                {adkApps.length > 0 ? adkApps.join(', ') : '-'}
              </dd>
            </div>
            <div className="flex items-center justify-between gap-4 py-2.5">
              <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldAppName')}</dt>
              <dd className="font-medium text-[var(--foreground)]">{adkAppInfo?.name || '-'}</dd>
            </div>
            <div className="flex items-center justify-between gap-4 py-2.5">
              <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldRootAgent')}</dt>
              <dd className="font-medium text-[var(--primary)]">{adkAppInfo?.rootAgentName || '-'}</dd>
            </div>
            <div className="flex items-center justify-between gap-4 py-2.5">
              <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldLanguage')}</dt>
              <dd className="font-medium text-[var(--foreground)]">{adkAppInfo?.language || '-'}</dd>
            </div>
            <div className="py-2.5">
              <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldDescription')}</dt>
              <dd className="mt-1 leading-relaxed text-[var(--foreground)]">
                {adkAppInfo?.description || '-'}
              </dd>
            </div>
          </dl>
        </section>

        <section className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-5">
          <div className="flex items-center justify-between gap-3">
            <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
              {t('runtime.adk.a2aHeading')}
            </h2>
            <CopyButton
              value={cardUrl}
              copyLabel={t('runtime.adk.copyCardUrl')}
              copiedLabel={t('common.copied')}
              variant="secondary"
              size="xs"
            />
          </div>

          <dl className="mt-4 divide-y divide-[var(--border)] text-[13px]">
            <div className="flex items-center justify-between gap-4 py-2.5">
              <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldCardName')}</dt>
              <dd className="font-medium text-[var(--foreground)]">{agentCard?.name || '-'}</dd>
            </div>
            <div className="flex items-center justify-between gap-4 py-2.5">
              <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldVersion')}</dt>
              <dd className="font-medium text-[var(--foreground)] tabular-nums">
                {agentCard?.version || '-'}
              </dd>
            </div>
            <div className="flex items-center justify-between gap-4 py-2.5">
              <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldStreaming')}</dt>
              <dd className="font-medium text-[var(--foreground)]">
                {agentCard?.capabilities?.streaming ? t('common.yes') : t('common.no')}
              </dd>
            </div>
            <div className="py-2.5">
              <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldInterfaces')}</dt>
              <dd className="mt-2 space-y-2">
                {a2aEndpoints.length === 0 ? (
                  <span className="text-[var(--muted-foreground)]">-</span>
                ) : (
                  a2aEndpoints.map((ep) => (
                    <div
                      key={`${ep.url}:${ep.version ?? ''}`}
                      className="flex items-center justify-between gap-2 rounded-lg border border-[var(--border)] bg-[var(--secondary)] px-3 py-2"
                    >
                      <div className="min-w-0">
                        <div className="truncate font-mono text-[12px] text-[var(--foreground)]">{ep.url}</div>
                        <div className="text-[12px] text-[var(--muted-foreground)]">
                          {ep.binding}
                          {ep.version ? ` · v${ep.version}` : ''}
                        </div>
                      </div>
                      <CopyButton
                        value={ep.url}
                        copyLabel={t('common.copy')}
                        copiedLabel={t('common.copied')}
                        variant="ghost"
                        size="xs"
                      />
                    </div>
                  ))
                )}
              </dd>
            </div>
            <div className="py-2.5">
              <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldSkills')}</dt>
              <dd className="mt-2">
                {(agentCard?.skills?.length ?? 0) === 0 ? (
                  <span className="text-[var(--muted-foreground)]">{t('runtime.adk.noSkills')}</span>
                ) : (
                  <div className="divide-y divide-[var(--border)]">
                    {(agentCard?.skills ?? []).map((sk) => (
                      <div key={sk.id || sk.name} className="py-2 first:pt-0 last:pb-0">
                        <div className="font-medium text-[var(--foreground)]">{sk.name}</div>
                        {sk.description && (
                          <div className="mt-0.5 text-[13px] text-[var(--muted-foreground)]">{sk.description}</div>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </dd>
            </div>
          </dl>
        </section>
      </div>

      <section className="space-y-4">
        <div className="flex flex-wrap items-baseline justify-between gap-2">
          <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
            {t('runtime.adk.toolsHeading')}
          </h2>
          <span className="text-[13px] text-[var(--muted-foreground)] tabular-nums">
            {t('runtime.adk.toolsCount', { count: declaredTools.length })}
          </span>
        </div>

        {declaredTools.length === 0 ? (
          <div className="rounded-xl border border-[var(--border)] bg-[var(--card)]">
            <EmptyState message={t('runtime.adk.noTools')} />
          </div>
        ) : (
          <Table>
            <TableHead>
              <tr>
                <TableHeaderCell>{t('runtime.adk.colAgent')}</TableHeaderCell>
                <TableHeaderCell>{t('runtime.adk.colToolName')}</TableHeaderCell>
                <TableHeaderCell>{t('runtime.adk.colToolDesc')}</TableHeaderCell>
                <TableHeaderCell className="text-right">{t('runtime.adk.colParams')}</TableHeaderCell>
              </tr>
            </TableHead>
            <TableBody>
              {declaredTools.map((row) => (
                <TableRow key={`${row.agentName}:${row.toolName}`}>
                  <TableCell className="text-[var(--muted-foreground)]">{row.agentName}</TableCell>
                  <TableCell>
                    <div className="text-[13px] font-medium text-[var(--primary)]">
                      {formatToolLabel(row.toolName, locale)}
                    </div>
                    <div className="font-mono text-[11px] text-[var(--muted-foreground)]">{row.toolName}</div>
                  </TableCell>
                  <TableCell className="max-w-[520px] leading-relaxed text-[var(--muted-foreground)]">
                    {row.description}
                  </TableCell>
                  <TableCell className="text-right text-[var(--foreground)] tabular-nums">
                    {row.paramCount}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </section>

      <section className="flex flex-col justify-between gap-4 rounded-xl border border-[var(--border)] bg-[var(--card)] p-5 sm:flex-row sm:items-center">
        <div className="min-w-0">
          <h2 className="text-[15px] font-semibold text-[var(--foreground)]">{t('runtime.adk.cliHeading')}</h2>
          <p className="mt-1 text-[13px] text-[var(--muted-foreground)]">{t('runtime.adk.cliDesc')}</p>
        </div>
        <div className="flex shrink-0 items-center gap-2 rounded-lg border border-[var(--border)] bg-[var(--secondary)] px-3.5 py-2 text-[var(--foreground)]">
          <Terminal className="h-4 w-4 text-[var(--primary)]" />
          <code className="font-mono text-[13px]">{cliCommand}</code>
          <CopyButton
            value={cliCommand}
            copyLabel={t('common.copy')}
            copiedLabel={t('common.copied')}
            variant="ghost"
            size="xs"
            className="ml-1 text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
          />
        </div>
      </section>
    </>
  )
}

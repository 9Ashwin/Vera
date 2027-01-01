import { lazy, Suspense, useEffect } from 'react'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import { I18nProvider, useI18n } from '@/i18n'
import { ThemeProvider } from '@/lib/theme'

const visitorPages =
  import.meta.env.VITE_APP_MODE !== 'desk'
    ? {
        VisitorChatPage: lazy(() =>
          import('@/pages/VisitorChatPage').then((m) => ({ default: m.VisitorChatPage })),
        ),
        EmbedChannelPage: lazy(() =>
          import('@/pages/EmbedChannelPage').then((m) => ({ default: m.EmbedChannelPage })),
        ),
      }
    : null

const deskPages =
  import.meta.env.VITE_APP_MODE !== 'visitor'
    ? {
        DeskLoginPage: lazy(() =>
          import('@/pages/DeskLoginPage').then((m) => ({ default: m.DeskLoginPage })),
        ),
        DeskInvitePage: lazy(() =>
          import('@/pages/DeskInvitePage').then((m) => ({ default: m.DeskInvitePage })),
        ),
        DeskLayout: lazy(() =>
          import('@/pages/DeskLayout').then((m) => ({ default: m.DeskLayout })),
        ),
        DeskWorkbenchPage: lazy(() =>
          import('@/pages/DeskWorkbenchPage').then((m) => ({ default: m.DeskWorkbenchPage })),
        ),
        DeskApprovalsPage: lazy(() =>
          import('@/pages/DeskApprovalsPage').then((m) => ({ default: m.DeskApprovalsPage })),
        ),
        DeskTicketsPage: lazy(() =>
          import('@/pages/DeskTicketsPage').then((m) => ({ default: m.DeskTicketsPage })),
        ),
        DeskJobsPage: lazy(() =>
          import('@/pages/DeskJobsPage').then((m) => ({ default: m.DeskJobsPage })),
        ),
        DeskKnowledgePage: lazy(() =>
          import('@/pages/DeskKnowledgePage').then((m) => ({ default: m.DeskKnowledgePage })),
        ),
        DeskEvalsPage: lazy(() =>
          import('@/pages/DeskEvalsPage').then((m) => ({ default: m.DeskEvalsPage })),
        ),
        DeskMetricsPage: lazy(() =>
          import('@/pages/DeskMetricsPage').then((m) => ({ default: m.DeskMetricsPage })),
        ),
        DeskRuntimePage: lazy(() =>
          import('@/pages/DeskRuntimePage').then((m) => ({ default: m.DeskRuntimePage })),
        ),
        DeskSettingsPage: lazy(() =>
          import('@/pages/DeskSettingsPage').then((m) => ({ default: m.DeskSettingsPage })),
        ),
      }
    : null

function TitleSync() {
  const { locale } = useI18n()
  useEffect(() => {
    if (import.meta.env.VITE_APP_MODE === 'visitor') {
      document.title = locale === 'en' ? 'Vera · Customer Support' : 'Vera · 智能客服中心'
    } else if (import.meta.env.VITE_APP_MODE === 'desk') {
      document.title = locale === 'en' ? 'Vera · Operator Desk' : 'Vera · 坐席运营工作台'
    } else {
      document.title = locale === 'en' ? 'Vera · AI Support Platform' : 'Vera · 智能客服系统'
    }
  }, [locale])
  return null
}

const routeFallback = <div className="min-h-screen bg-[var(--background)]" />

export function App() {
  const routes =
    import.meta.env.VITE_APP_MODE === 'visitor' && visitorPages ? (
      <Routes>
        <Route path="/" element={<visitorPages.VisitorChatPage />} />
        <Route path="/chat" element={<visitorPages.VisitorChatPage />} />
        <Route path="/embed/:channelId" element={<visitorPages.EmbedChannelPage />} />
        <Route path="/embed" element={<visitorPages.VisitorChatPage embedMode />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    ) : import.meta.env.VITE_APP_MODE === 'desk' && deskPages ? (
      <Routes>
        <Route path="/desk/login" element={<deskPages.DeskLoginPage />} />
        <Route path="/desk/invite" element={<deskPages.DeskInvitePage />} />
        <Route path="/desk" element={<deskPages.DeskLayout />}>
          <Route index element={<deskPages.DeskWorkbenchPage />} />
          <Route path="tickets" element={<deskPages.DeskTicketsPage />} />
          <Route path="jobs" element={<deskPages.DeskJobsPage />} />
          <Route path="approvals" element={<deskPages.DeskApprovalsPage />} />
          <Route path="knowledge" element={<deskPages.DeskKnowledgePage />} />
          <Route path="evals" element={<deskPages.DeskEvalsPage />} />
          <Route path="metrics" element={<deskPages.DeskMetricsPage />} />
          <Route path="runtime" element={<deskPages.DeskRuntimePage />} />
          <Route path="settings" element={<deskPages.DeskSettingsPage />} />
        </Route>
        <Route path="*" element={<Navigate to="/desk" replace />} />
      </Routes>
    ) : visitorPages && deskPages ? (
      <Routes>
        <Route path="/" element={<visitorPages.VisitorChatPage />} />
        <Route path="/chat" element={<visitorPages.VisitorChatPage />} />
        <Route path="/embed/:channelId" element={<visitorPages.EmbedChannelPage />} />
        <Route path="/embed" element={<visitorPages.VisitorChatPage embedMode />} />
        <Route path="/desk/login" element={<deskPages.DeskLoginPage />} />
        <Route path="/desk/invite" element={<deskPages.DeskInvitePage />} />
        <Route path="/desk" element={<deskPages.DeskLayout />}>
          <Route index element={<deskPages.DeskWorkbenchPage />} />
          <Route path="tickets" element={<deskPages.DeskTicketsPage />} />
          <Route path="jobs" element={<deskPages.DeskJobsPage />} />
          <Route path="approvals" element={<deskPages.DeskApprovalsPage />} />
          <Route path="knowledge" element={<deskPages.DeskKnowledgePage />} />
          <Route path="evals" element={<deskPages.DeskEvalsPage />} />
          <Route path="metrics" element={<deskPages.DeskMetricsPage />} />
          <Route path="runtime" element={<deskPages.DeskRuntimePage />} />
          <Route path="settings" element={<deskPages.DeskSettingsPage />} />
        </Route>
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    ) : null

  return (
    <ThemeProvider>
      <I18nProvider>
        <TitleSync />
        <BrowserRouter>
          <Suspense fallback={routeFallback}>{routes}</Suspense>
        </BrowserRouter>
      </I18nProvider>
    </ThemeProvider>
  )
}

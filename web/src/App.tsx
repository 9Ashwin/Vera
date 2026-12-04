import { useEffect } from 'react'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import { I18nProvider, useI18n } from '@/lib/i18n'
import { VisitorChatPage } from '@/pages/VisitorChatPage'
import { DeskLoginPage } from '@/pages/DeskLoginPage'
import { DeskInvitePage } from '@/pages/DeskInvitePage'
import { DeskLayout } from '@/pages/DeskLayout'
import { DeskWorkbenchPage } from '@/pages/DeskWorkbenchPage'
import { DeskApprovalsPage } from '@/pages/DeskApprovalsPage'
import { DeskTicketsPage } from '@/pages/DeskTicketsPage'
import { DeskKnowledgePage } from '@/pages/DeskKnowledgePage'
import { DeskEvalsPage } from '@/pages/DeskEvalsPage'
import { DeskMetricsPage } from '@/pages/DeskMetricsPage'
import { DeskRuntimePage } from '@/pages/DeskRuntimePage'
import { DeskSettingsPage } from '@/pages/DeskSettingsPage'

export const APP_MODE = (import.meta.env.VITE_APP_MODE as 'visitor' | 'desk' | 'all' | undefined) ?? 'all'

function TitleSync() {
  const { locale } = useI18n()
  useEffect(() => {
    if (APP_MODE === 'visitor') {
      document.title = locale === 'en' ? 'Vera · Customer Support' : 'Vera · 智能客服中心'
    } else if (APP_MODE === 'desk') {
      document.title = locale === 'en' ? 'Vera · Operator Desk' : 'Vera · 坐席运营工作台'
    } else {
      document.title = locale === 'en' ? 'Vera · AI Support Platform' : 'Vera · 智能客服系统'
    }
  }, [locale])
  return null
}

export function App() {
  if (APP_MODE === 'visitor') {
    return (
      <I18nProvider>
        <TitleSync />
        <BrowserRouter>
          <Routes>
            <Route path="/" element={<VisitorChatPage />} />
            <Route path="/chat" element={<VisitorChatPage />} />
            <Route path="/embed" element={<VisitorChatPage embedMode />} />
            <Route path="*" element={<Navigate to="/" replace />} />
          </Routes>
        </BrowserRouter>
      </I18nProvider>
    )
  }

  if (APP_MODE === 'desk') {
    return (
      <I18nProvider>
        <TitleSync />
        <BrowserRouter>
          <Routes>
            <Route path="/desk/login" element={<DeskLoginPage />} />
            <Route path="/desk/invite" element={<DeskInvitePage />} />
            <Route path="/desk" element={<DeskLayout />}>
              <Route index element={<DeskWorkbenchPage />} />
              <Route path="workbench" element={<DeskWorkbenchPage />} />
              <Route path="tickets" element={<DeskTicketsPage />} />
              <Route path="approvals" element={<DeskApprovalsPage />} />
              <Route path="knowledge" element={<DeskKnowledgePage />} />
              <Route path="evals" element={<DeskEvalsPage />} />
              <Route path="metrics" element={<DeskMetricsPage />} />
              <Route path="runtime" element={<DeskRuntimePage />} />
              <Route path="settings" element={<DeskSettingsPage />} />
            </Route>
            <Route path="*" element={<Navigate to="/desk" replace />} />
          </Routes>
        </BrowserRouter>
      </I18nProvider>
    )
  }

  return (
    <I18nProvider>
      <TitleSync />
      <BrowserRouter>
        <Routes>
          <Route path="/" element={<Navigate to="/chat" replace />} />
          <Route path="/chat" element={<VisitorChatPage />} />
          <Route path="/embed" element={<VisitorChatPage embedMode />} />
          <Route path="/desk/login" element={<DeskLoginPage />} />
          <Route path="/desk/invite" element={<DeskInvitePage />} />
          <Route path="/desk" element={<DeskLayout />}>
            <Route index element={<DeskWorkbenchPage />} />
            <Route path="workbench" element={<DeskWorkbenchPage />} />
            <Route path="tickets" element={<DeskTicketsPage />} />
            <Route path="approvals" element={<DeskApprovalsPage />} />
            <Route path="knowledge" element={<DeskKnowledgePage />} />
            <Route path="evals" element={<DeskEvalsPage />} />
            <Route path="metrics" element={<DeskMetricsPage />} />
            <Route path="runtime" element={<DeskRuntimePage />} />
            <Route path="settings" element={<DeskSettingsPage />} />
          </Route>
          <Route path="*" element={<Navigate to="/chat" replace />} />
        </Routes>
      </BrowserRouter>
    </I18nProvider>
  )
}

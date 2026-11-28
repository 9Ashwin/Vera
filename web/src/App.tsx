import { useEffect } from 'react'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import { VisitorChatPage } from '@/pages/VisitorChatPage'
import { DeskLoginPage } from '@/pages/DeskLoginPage'
import { DeskLayout } from '@/pages/DeskLayout'
import { DeskWorkbenchPage } from '@/pages/DeskWorkbenchPage'
import { DeskApprovalsPage } from '@/pages/DeskApprovalsPage'
import { DeskTicketsPage } from '@/pages/DeskTicketsPage'
import { DeskKnowledgePage } from '@/pages/DeskKnowledgePage'
import { DeskEvalsPage } from '@/pages/DeskEvalsPage'
import { DeskMetricsPage } from '@/pages/DeskMetricsPage'
import { DeskSettingsPage } from '@/pages/DeskSettingsPage'

export const APP_MODE = (import.meta.env.VITE_APP_MODE as 'visitor' | 'desk' | 'all' | undefined) ?? 'all'

export function App() {
  useEffect(() => {
    if (APP_MODE === 'visitor') {
      document.title = 'RelayDesk · 智能客服中心'
    } else if (APP_MODE === 'desk') {
      document.title = 'RelayDesk · 坐席运营工作台'
    } else {
      document.title = 'RelayDesk · 智能客服系统'
    }
  }, [])

  if (APP_MODE === 'visitor') {
    return (
      <BrowserRouter>
        <Routes>
          <Route path="/" element={<VisitorChatPage />} />
          <Route path="/chat" element={<VisitorChatPage />} />
          <Route path="/embed" element={<VisitorChatPage embedMode />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      </BrowserRouter>
    )
  }

  if (APP_MODE === 'desk') {
    return (
      <BrowserRouter>
        <Routes>
          <Route path="/desk/login" element={<DeskLoginPage />} />
          <Route path="/desk" element={<DeskLayout />}>
            <Route index element={<DeskWorkbenchPage />} />
            <Route path="tickets" element={<DeskTicketsPage />} />
            <Route path="approvals" element={<DeskApprovalsPage />} />
            <Route path="knowledge" element={<DeskKnowledgePage />} />
            <Route path="evals" element={<DeskEvalsPage />} />
            <Route path="metrics" element={<DeskMetricsPage />} />
            <Route path="settings" element={<DeskSettingsPage />} />
          </Route>
          <Route path="*" element={<Navigate to="/desk" replace />} />
        </Routes>
      </BrowserRouter>
    )
  }

  return (
    <BrowserRouter>
      <Routes>
        <Route path="/" element={<Navigate to="/chat" replace />} />
        <Route path="/chat" element={<VisitorChatPage />} />
        <Route path="/embed" element={<VisitorChatPage embedMode />} />
        <Route path="/desk/login" element={<DeskLoginPage />} />
        <Route path="/desk" element={<DeskLayout />}>
          <Route index element={<DeskWorkbenchPage />} />
          <Route path="tickets" element={<DeskTicketsPage />} />
          <Route path="approvals" element={<DeskApprovalsPage />} />
          <Route path="knowledge" element={<DeskKnowledgePage />} />
          <Route path="evals" element={<DeskEvalsPage />} />
          <Route path="metrics" element={<DeskMetricsPage />} />
          <Route path="settings" element={<DeskSettingsPage />} />
        </Route>
        <Route path="*" element={<Navigate to="/chat" replace />} />
      </Routes>
    </BrowserRouter>
  )
}

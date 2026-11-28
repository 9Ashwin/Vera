import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import { VisitorChatPage } from '@/pages/VisitorChatPage'
import { DeskLoginPage } from '@/pages/DeskLoginPage'
import { DeskLayout } from '@/pages/DeskLayout'
import { DeskWorkbenchPage } from '@/pages/DeskWorkbenchPage'
import { DeskApprovalsPage } from '@/pages/DeskApprovalsPage'
import { DeskKnowledgePage } from '@/pages/DeskKnowledgePage'
import { DeskMetricsPage } from '@/pages/DeskMetricsPage'
import { DeskTicketsPage } from '@/pages/DeskTicketsPage'
import { DeskEvalsPage } from '@/pages/DeskEvalsPage'

export function App() {
  return (
    <BrowserRouter>
      <Routes>
        <Route path="/" element={<Navigate to="/chat" replace />} />
        <Route path="/chat" element={<VisitorChatPage />} />
        <Route path="/desk/login" element={<DeskLoginPage />} />
        <Route path="/desk" element={<DeskLayout />}>
          <Route index element={<DeskWorkbenchPage />} />
          <Route path="tickets" element={<DeskTicketsPage />} />
          <Route path="approvals" element={<DeskApprovalsPage />} />
          <Route path="knowledge" element={<DeskKnowledgePage />} />
          <Route path="evals" element={<DeskEvalsPage />} />
          <Route path="metrics" element={<DeskMetricsPage />} />
        </Route>
        <Route path="*" element={<Navigate to="/chat" replace />} />
      </Routes>
    </BrowserRouter>
  )
}

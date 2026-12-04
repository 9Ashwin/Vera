import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import './index.css'
import { I18nProvider } from '@/i18n'
import { ThemeProvider } from '@/lib/theme'
import { EmbedChannelPage } from '@/pages/EmbedChannelPage'
import { VisitorChatPage } from '@/pages/VisitorChatPage'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ThemeProvider>
      <I18nProvider>
        <BrowserRouter>
          <Routes>
            <Route path="/embed/:channelId" element={<EmbedChannelPage />} />
            <Route path="/embed" element={<VisitorChatPage embedMode />} />
            <Route path="*" element={<Navigate to="/embed" replace />} />
          </Routes>
        </BrowserRouter>
      </I18nProvider>
    </ThemeProvider>
  </StrictMode>,
)

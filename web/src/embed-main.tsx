import { lazy, StrictMode, Suspense } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import './index.css'
import { detectInitialLocale, ensureLocaleLoaded, I18nProvider } from '@/i18n'
import { ThemeProvider } from '@/lib/theme'

const EmbedChannelPage = lazy(() =>
  import('@/pages/EmbedChannelPage').then((m) => ({ default: m.EmbedChannelPage })),
)
const VisitorChatPage = lazy(() =>
  import('@/pages/VisitorChatPage').then((m) => ({ default: m.VisitorChatPage })),
)

const routeFallback = <div className="min-h-screen bg-[var(--background)]" />

void ensureLocaleLoaded(detectInitialLocale())
  .catch(() => {})
  .finally(() => {
    createRoot(document.getElementById('root')!).render(
      <StrictMode>
        <ThemeProvider>
          <I18nProvider>
            <BrowserRouter>
              <Suspense fallback={routeFallback}>
                <Routes>
                  <Route path="/embed/:channelId" element={<EmbedChannelPage />} />
                  <Route path="/embed" element={<VisitorChatPage embedMode />} />
                  <Route path="*" element={<Navigate to="/embed" replace />} />
                </Routes>
              </Suspense>
            </BrowserRouter>
          </I18nProvider>
        </ThemeProvider>
      </StrictMode>,
    )
  })

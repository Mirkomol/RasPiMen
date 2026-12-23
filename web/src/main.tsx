import '@fontsource-variable/geist'
import '@fontsource-variable/geist-mono'
import './index.css'
import './lib/theme'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router'
import { App } from './App'
import { FeedbackProvider } from './components/ui'
import { ApiError } from './lib/api'
import { I18nProvider } from './lib/i18n'

const client = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 2000,
      // Only connection problems are worth repeating.
      retry: (count, e) => count < 2 && e instanceof ApiError && e.status === 0,
    },
  },
})

const root = document.getElementById('root')
if (!root) throw new Error('#root is missing')
createRoot(root).render(
  <StrictMode>
    <QueryClientProvider client={client}>
      <I18nProvider>
        <FeedbackProvider>
          <BrowserRouter>
            <App />
          </BrowserRouter>
        </FeedbackProvider>
      </I18nProvider>
    </QueryClientProvider>
  </StrictMode>,
)

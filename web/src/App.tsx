import { useQuery, useQueryClient } from '@tanstack/react-query'
import { lazy, useEffect } from 'react'
import { Navigate, Route, Routes } from 'react-router'
import { Layout } from './components/Layout'
import { Loaded } from './components/ui'
import { api, type AuthStatus, signedOut } from './lib/api'
import { MetricsProvider } from './lib/metrics'
import { DockerPage } from './pages/Docker'
import { FilesPage } from './pages/Files'
import { GpioPage } from './pages/Gpio'
import { NetworkPage } from './pages/Network'
import { OverviewPage } from './pages/Overview'
import { ProcessesPage } from './pages/Processes'
import { ServicesPage } from './pages/Services'
import { SettingsPage } from './pages/Settings'
import { SignInPage } from './pages/SignIn'
import { BotsPage } from './pages/Bots'
import { ProjectsPage } from './pages/Projects'
import { StorePage } from './pages/Store'
import { UpdatesPage } from './pages/Updates'

const TerminalPage = lazy(() => import('./pages/Terminal')) // xterm.js is large

/** The desktop app opens the panel with a one-time ticket in the address. */
async function authStatus() {
  const ticket = new URLSearchParams(location.hash.slice(1)).get('ticket')
  if (ticket) {
    history.replaceState(null, '', location.pathname)
    // If it fails, the normal sign-in page appears.
    await api.post('/auth/ticket', { ticket }).catch(() => {})
  }
  return api.get<AuthStatus>('/auth/status')
}

export function App() {
  const client = useQueryClient()
  const auth = useQuery({ queryKey: ['auth'], queryFn: authStatus, staleTime: Infinity })
  useEffect(() => {
    const onSignedOut = () => {
      client.removeQueries({ predicate: (q) => q.queryKey[0] !== 'auth' })
      void client.invalidateQueries({ queryKey: ['auth'] })
    }
    signedOut.addEventListener('signedout', onSignedOut)
    return () => signedOut.removeEventListener('signedout', onSignedOut)
  }, [client])
  return (
    <Loaded query={auth}>
      {(status) =>
        status.authenticated ? (
          <MetricsProvider>
            <Routes>
              <Route element={<Layout />}>
                <Route index element={<OverviewPage />} />
                <Route path="store" element={<StorePage />} />
                <Route path="bots" element={<BotsPage />} />
                <Route path="projects" element={<ProjectsPage />} />
                <Route path="docker" element={<DockerPage />} />
                <Route path="services" element={<ServicesPage />} />
                <Route path="processes" element={<ProcessesPage />} />
                <Route path="files" element={<FilesPage />} />
                <Route path="terminal" element={<TerminalPage />} />
                <Route path="gpio" element={<GpioPage />} />
                <Route path="network" element={<NetworkPage />} />
                <Route path="updates" element={<UpdatesPage />} />
                <Route path="settings" element={<SettingsPage />} />
                <Route path="*" element={<Navigate to="/" replace />} />
              </Route>
            </Routes>
          </MetricsProvider>
        ) : (
          <SignInPage setup={status.setupRequired} />
        )
      }
    </Loaded>
  )
}

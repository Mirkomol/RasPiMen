import {
  Bot, Boxes, CircuitBoard, Container, Cpu, FolderCode, FolderOpen, LayoutDashboard, type LucideIcon, Menu, Network, RefreshCw, ServerCog, Settings, SquareTerminal, WifiOff, X,
} from 'lucide-react'
import { Suspense, useState } from 'react'
import { NavLink, Outlet } from 'react-router'
import { useI18n } from '../lib/i18n'
import type { MessageKey } from '../lib/messages'
import { useMetrics } from '../lib/metrics'
import { IconButton } from './ui'

const nav: [string, MessageKey, LucideIcon][] = [
  ['/', 'nav_overview', LayoutDashboard],
  ['/store', 'nav_store', Boxes],
  ['/bots', 'nav_bots', Bot],
  ['/projects', 'nav_projects', FolderCode],
  ['/docker', 'nav_containers', Container],
  ['/services', 'nav_services', ServerCog],
  ['/processes', 'nav_processes', Cpu],
  ['/files', 'nav_files', FolderOpen],
  ['/terminal', 'nav_terminal', SquareTerminal],
  ['/gpio', 'nav_gpio', CircuitBoard],
  ['/network', 'nav_network', Network],
  ['/updates', 'nav_updates', RefreshCw],
  ['/settings', 'nav_settings', Settings],
]

export function Brand() {
  return (
    <span className="flex items-center gap-2.5 text-base font-semibold tracking-tight">
      <img src="/icon.svg" alt="" className="size-7" />
      RasPiMen
    </span>
  )
}

export function Layout() {
  const { t } = useI18n()
  const { connected } = useMetrics()
  const [open, setOpen] = useState(false)
  return (
    <div className="min-h-dvh md:grid md:grid-cols-[232px_minmax(0,1fr)]">
      <div className="sticky top-0 z-20 border-b bg-page md:h-dvh md:border-r md:border-b-0">
        <div className="flex h-14 items-center justify-between px-4 md:h-16 md:px-5">
          <Brand />
          <IconButton label={t('menu')} aria-expanded={open} icon={open ? X : Menu} onClick={() => setOpen(!open)} className="md:hidden" />
        </div>
        <nav className={`${open ? 'grid' : 'hidden'} max-h-[calc(100dvh-3.5rem)] gap-0.5 overflow-y-auto px-3 pb-3 md:grid`}>
          {nav.map(([to, key, Icon]) => (
            <NavLink
              key={to}
              to={to}
              end={to === '/'}
              onClick={() => setOpen(false)}
              className={({ isActive }) =>
                `flex h-9 items-center gap-3 rounded-lg px-2.5 font-medium transition ${isActive ? 'bg-raised text-ink [&>svg]:text-brand-ink' : 'text-muted hover:bg-raised/60 hover:text-ink'}`
              }
            >
              <Icon className="size-4" />
              {t(key)}
            </NavLink>
          ))}
        </nav>
      </div>
      <main className="mx-auto w-full max-w-6xl min-w-0 p-4 md:p-8">
        {!connected && (
          <div role="status" className="mb-4 flex items-center gap-2.5 rounded-xl border bg-surface px-4 py-3 text-warn">
            <WifiOff className="size-4 shrink-0" />
            {t('reconnecting')}
          </div>
        )}
        <Suspense>
          <Outlet />
        </Suspense>
      </main>
    </div>
  )
}

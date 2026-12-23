import { useQuery } from '@tanstack/react-query'
import { Play, RotateCw, ScrollText, Search, Square } from 'lucide-react'
import { useState } from 'react'
import { LogDialog } from '../components/LogDialog'
import { Card, Empty, IconButton, Input, Loaded, PageHeader, Segmented, Status, Table, type Tone, useConfirm } from '../components/ui'
import { api, type Service } from '../lib/api'
import { useAction } from '../lib/hooks'
import { useI18n } from '../lib/i18n'

type Filter = 'running' | 'failed' | 'all'
type Action = 'start' | 'stop' | 'restart' | 'enable' | 'disable'

const tone = (s: Service): Tone => (s.active === 'failed' ? 'bad' : s.active === 'active' ? 'good' : s.active.endsWith('ing') ? 'warn' : 'neutral')

export function ServicesPage() {
  const { t } = useI18n()
  const confirm = useConfirm()
  const [filter, setFilter] = useState<Filter>('running')
  const [search, setSearch] = useState('')
  const [logs, setLogs] = useState<string | null>(null)
  const q = useQuery({ queryKey: ['services'], queryFn: () => api.get<Service[]>('/services'), refetchInterval: 10_000 })
  const run = useAction(({ s, action }: { s: Service; action: Action }) => api.post(`/services/${encodeURIComponent(s.unit)}/${action}`), { refresh: [['services']], success: t('done') })
  const act = async (s: Service, action: Action) => {
    const risky = s.critical && (action === 'stop' || action === 'restart' || action === 'disable')
    if (risky && !(await confirm({ title: t('service_critical_title', { name: s.unit.replace('.service', '') }), body: t('service_critical_body'), action: t('continue'), danger: true }))) return
    run.mutate({ s, action })
  }
  const matches = (s: Service) => {
    if (!`${s.unit} ${s.description}`.toLowerCase().includes(search.toLowerCase())) return false
    return filter === 'all' || (filter === 'failed' ? s.active === 'failed' : s.active === 'active' && s.sub !== 'exited')
  }
  return (
    <>
      <PageHeader title={t('nav_services')}>
        <Segmented label={t('status')} value={filter} onChange={setFilter} options={[{ value: 'running', label: t('running') }, { value: 'failed', label: t('service_failed') }, { value: 'all', label: t('all') }]} />
        <Input type="search" aria-label={t('search')} placeholder={t('search')} value={search} onChange={(e) => setSearch(e.target.value)} className="sm:w-56" />
      </PageHeader>
      <Card>
        <Loaded query={q}>
          {(all) => {
            const list = all.filter(matches)
            if (list.length === 0) return <Empty icon={Search} title={t('nothing_found')} />
            return (
              <Table head={<><th>{t('name')}</th><th>{t('status')}</th><th className="max-sm:hidden">{t('service_startup')}</th><th><span className="sr-only">{t('actions')}</span></th></>}>
                {list.map((s) => {
                  const active = s.active === 'active'
                  const busy = run.isPending && run.variables.s.unit === s.unit
                  const switchable = s.startup === 'enabled' || s.startup === 'disabled'
                  return (
                    <tr key={s.unit}>
                      <td className="max-w-[34vw] sm:max-w-md">
                        <div className="truncate font-medium">{s.unit.replace('.service', '')}</div>
                        <div className="truncate text-xs text-muted">{s.description}</div>
                      </td>
                      <td><Status tone={tone(s)}>{s.active === 'failed' ? t('service_failed') : active ? (s.sub === 'exited' ? t('done') : t('running')) : t('stopped')}</Status></td>
                      <td className="max-sm:hidden">
                        {switchable ? (
                          <button
                            type="button"
                            role="switch"
                            aria-checked={s.startup === 'enabled'}
                            aria-label={`${s.unit}: ${t(s.startup === 'enabled' ? 'service_disable' : 'service_enable')}`}
                            disabled={busy}
                            onClick={() => void act(s, s.startup === 'enabled' ? 'disable' : 'enable')}
                            className="group flex items-center gap-2 text-muted"
                          >
                            <span className="flex h-5 w-9 items-center rounded-full bg-line px-0.5 transition group-aria-checked:bg-series-1"><span className="size-4 rounded-full bg-white shadow-sm transition group-aria-checked:translate-x-4" /></span>
                            {t(s.startup === 'enabled' ? 'service_on' : 'service_off')}
                          </button>
                        ) : (
                          <span className="text-muted">{s.startup || '–'}</span>
                        )}
                      </td>
                      <td>
                        <div className="flex justify-end">
                          <IconButton label={`${t('logs')}: ${s.unit}`} icon={ScrollText} onClick={() => setLogs(s.unit)} />
                          {active ? (
                            <>
                              <IconButton label={`${t('restart')}: ${s.unit}`} icon={RotateCw} busy={busy} onClick={() => void act(s, 'restart')} />
                              <IconButton label={`${t('stop')}: ${s.unit}`} icon={Square} disabled={busy} onClick={() => void act(s, 'stop')} />
                            </>
                          ) : (
                            <IconButton label={`${t('start')}: ${s.unit}`} icon={Play} busy={busy} disabled={s.startup === 'masked'} onClick={() => void act(s, 'start')} />
                          )}
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </Table>
            )
          }}
        </Loaded>
      </Card>
      {logs && <LogDialog title={logs} path={`/services/${encodeURIComponent(logs)}/logs`} onClose={() => setLogs(null)} />}
    </>
  )
}

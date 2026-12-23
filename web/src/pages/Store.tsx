import { useQuery } from '@tanstack/react-query'
import {
  Activity, Box, Clapperboard, Cloud, Container, Download, ExternalLink, GitBranch, House, Images, KeyRound, type LucideIcon, Play, RefreshCw, Settings2, Shield, Square, Trash2, Waypoints, Workflow,
} from 'lucide-react'
import { type FormEvent, type ReactNode, useState } from 'react'
import { JobDialog } from '../components/JobDialog'
import { Button, Card, Dialog, Field, IconButton, Loaded, Notice, PageHeader, Segmented, Status } from '../components/ui'
import { api, type Job, type StoreApp } from '../lib/api'
import { bytes } from '../lib/format'
import { useAction } from '../lib/hooks'
import { useI18n } from '../lib/i18n'
import { type MessageKey, messages } from '../lib/messages'
import { useMetrics } from '../lib/metrics'

const icons: Record<string, LucideIcon> = {
  activity: Activity, clapperboard: Clapperboard, cloud: Cloud, container: Container, 'git-branch': GitBranch, house: House, images: Images,
  'key-round': KeyRound, 'refresh-cw': RefreshCw, shield: Shield, waypoints: Waypoints, workflow: Workflow,
}

export function StorePage() {
  const { t } = useI18n()
  const [category, setCategory] = useState('all')
  const [installing, setInstalling] = useState<StoreApp | null>(null)
  const [removing, setRemoving] = useState<StoreApp | null>(null)
  const [settings, setSettings] = useState<StoreApp | null>(null)
  const [job, setJob] = useState<Job | null>(null)
  const q = useQuery({ queryKey: ['apps'], queryFn: () => api.get<StoreApp[]>('/store/apps'), refetchInterval: 10_000 })
  const run = useAction(({ app, action }: { app: StoreApp; action: string }) => api.post<Job>(`/store/apps/${app.id}/${action}`), { refresh: [['apps']], onSuccess: setJob })
  const catLabel = (c: string) => (`cat_${c}` in messages ? t(`cat_${c}` as MessageKey) : c)
  return (
    <>
      <PageHeader title={t('nav_store')} help={t('store_help')} />
      <Loaded query={q}>
        {(apps) => {
          const installed = apps.filter((a) => a.installed)
          const available = apps.filter((a) => !a.installed && (category === 'all' || a.category === category))
          const categories = [...new Set(apps.filter((a) => !a.installed).map((a) => a.category))].sort()
          return (
            <>
              {installed.length > 0 && (
                <section className="mb-8">
                  <h2 className="mb-3 font-medium">{t('installed')}</h2>
                  <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
                    {installed.map((a) => (
                      <InstalledCard key={a.id} app={a} busy={run.isPending && run.variables.app.id === a.id} onAction={(action) => run.mutate({ app: a, action })} onRemove={() => setRemoving(a)} onSettings={() => setSettings(a)} />
                    ))}
                  </div>
                </section>
              )}
              <div className="mb-4">
                <Segmented label={t('nav_store')} value={category} onChange={setCategory} options={[{ value: 'all', label: t('all') }, ...categories.map((c) => ({ value: c, label: catLabel(c) }))]} />
              </div>
              <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
                {available.map((a) => (
                  <Card key={a.id} className="flex flex-col p-4">
                    <AppTitle app={a} note={catLabel(a.category)} />
                    <Description app={a} />
                    <div className="mt-auto flex items-center justify-between pt-4">
                      <a href={a.website} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1.5 text-muted hover:text-ink">{t('website')}<ExternalLink className="size-3.5" /></a>
                      <Button icon={Download} onClick={() => setInstalling(a)}>{t('install')}</Button>
                    </div>
                  </Card>
                ))}
              </div>
            </>
          )
        }}
      </Loaded>
      {installing && <InstallDialog app={installing} onClose={() => setInstalling(null)} onStarted={(j) => { setInstalling(null); setJob(j) }} />}
      {removing && <UninstallDialog app={removing} onClose={() => setRemoving(null)} onStarted={(j) => { setRemoving(null); setJob(j) }} />}
      {settings && <SettingsDialog app={settings} onClose={() => setSettings(null)} />}
      {job && <JobDialog key={job.id} job={job} onClose={() => setJob(null)} />}
    </>
  )
}

function AppTitle({ app, note }: { app: StoreApp; note: ReactNode }) {
  const Icon = icons[app.icon] ?? Box
  return (
    <div className="flex items-center gap-3">
      <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-raised"><Icon className="size-5 text-brand-ink" /></span>
      <div className="min-w-0"><h3 className="truncate font-semibold">{app.name}</h3><div className="text-xs text-muted">{note}</div></div>
    </div>
  )
}

function Description({ app }: { app: StoreApp }) {
  const { lang } = useI18n()
  return <p className="mt-3 text-muted">{app.description[lang]}</p>
}

function InstalledCard({ app, busy, onAction, onRemove, onSettings }: { app: StoreApp; busy: boolean; onAction: (a: string) => void; onRemove: () => void; onSettings: () => void }) {
  const { t } = useI18n()
  const up = app.state === 'running' || app.state === 'partial'
  const url = `${app.webScheme ?? 'http'}://${location.hostname}:${app.port}${app.webPath ?? ''}`
  return (
    <Card className="p-4">
      <div className="flex items-start justify-between gap-2">
        <AppTitle app={app} note={<Status tone={app.state === 'running' ? 'good' : app.state === 'partial' ? 'warn' : 'neutral'}>{t(app.state === 'running' ? 'running' : app.state === 'partial' ? 'app_partial' : 'stopped')}</Status>} />
        {up && <a href={url} target="_blank" rel="noreferrer" className="inline-flex h-9 items-center gap-1.5 rounded-lg bg-brand px-3 font-medium text-white hover:brightness-110">{t('open')}<ExternalLink className="size-3.5" /></a>}
      </div>
      <div className="mt-4 -mb-1.5 -ml-2 flex">
        {up ? <IconButton label={`${t('stop')}: ${app.name}`} icon={Square} busy={busy} onClick={() => onAction('stop')} /> : <IconButton label={`${t('start')}: ${app.name}`} icon={Play} busy={busy} onClick={() => onAction('start')} />}
        <IconButton label={`${t('update')}: ${app.name}`} icon={RefreshCw} disabled={busy} onClick={() => onAction('update')} />
        <IconButton label={`${t('app_settings')}: ${app.name}`} icon={Settings2} onClick={onSettings} />
        <IconButton label={`${t('uninstall')}: ${app.name}`} icon={Trash2} disabled={busy} onClick={onRemove} />
      </div>
    </Card>
  )
}

function InstallDialog({ app, onClose, onStarted }: { app: StoreApp; onClose: () => void; onStarted: (j: Job) => void }) {
  const { t, lang } = useI18n()
  const total = useMetrics().samples.at(-1)?.memTotal ?? 0
  const [values, setValues] = useState<Record<string, string>>(() => Object.fromEntries(app.fields.filter((f) => !f.hidden).map((f) => [f.key, f.default ?? ''])))
  const install = useAction(() => api.post<Job>(`/store/apps/${app.id}/install`, { settings: values }), { refresh: [['apps']], onSuccess: onStarted })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    install.mutate()
  }
  const need = app.minMemoryMB * 1024 * 1024
  return (
    <Dialog
      title={t('install_title', { name: app.name })}
      onClose={onClose}
      footer={<><Button onClick={onClose}>{t('cancel')}</Button><Button variant="primary" type="submit" form="install" busy={install.isPending}>{t('install')}</Button></>}
    >
      <form id="install" onSubmit={submit} className="space-y-4">
        {app.notes && <Notice>{app.notes[lang]}</Notice>}
        {total > 0 && total < need && <Notice tone="bad">{t('low_memory', { need: bytes(need), have: bytes(total) })}</Notice>}
        {app.fields.filter((f) => !f.hidden).map((f) => (
          <Field
            key={f.key}
            label={f.label[lang]}
            type={f.type === 'password' ? 'password' : 'text'}
            inputMode={f.type === 'port' ? 'numeric' : undefined}
            autoComplete={f.type === 'password' ? 'new-password' : 'off'}
            hint={f.generate ? t('leave_empty') : undefined}
            required={!f.generate}
            value={values[f.key] ?? ''}
            onChange={(e) => setValues({ ...values, [f.key]: e.target.value })}
          />
        ))}
      </form>
    </Dialog>
  )
}

function UninstallDialog({ app, onClose, onStarted }: { app: StoreApp; onClose: () => void; onStarted: (j: Job) => void }) {
  const { t } = useI18n()
  const [purge, setPurge] = useState(false)
  const remove = useAction(() => api.post<Job>(`/store/apps/${app.id}/uninstall`, { purge }), { refresh: [['apps']], onSuccess: onStarted })
  return (
    <Dialog
      title={t('uninstall_title', { name: app.name })}
      onClose={onClose}
      footer={<><Button onClick={onClose}>{t('cancel')}</Button><Button variant="danger" busy={remove.isPending} onClick={() => remove.mutate()}>{t('uninstall')}</Button></>}
    >
      <p className="text-muted">{t('uninstall_body')}</p>
      <label className="mt-4 flex items-center gap-2.5"><input type="checkbox" checked={purge} onChange={(e) => setPurge(e.target.checked)} />{t('uninstall_purge')}</label>
    </Dialog>
  )
}

function SettingsDialog({ app, onClose }: { app: StoreApp; onClose: () => void }) {
  const { t, lang } = useI18n()
  const q = useQuery({ queryKey: ['app-settings', app.id], queryFn: () => api.get<Record<string, string>>(`/store/apps/${app.id}/settings`), gcTime: 0 })
  return (
    <Dialog title={`${app.name}: ${t('app_settings')}`} onClose={onClose}>
      {app.notes && <Notice>{app.notes[lang]}</Notice>}
      <Loaded query={q}>
        {(env) => (
          <dl className="mt-4 space-y-3">
            {app.fields.filter((f) => !f.hidden).map((f) => (
              <div key={f.key}><dt className="text-muted">{f.label[lang]}</dt><dd className="font-mono break-all select-all">{env[f.key]}</dd></div>
            ))}
          </dl>
        )}
      </Loaded>
    </Dialog>
  )
}

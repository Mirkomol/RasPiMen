import { useQuery } from '@tanstack/react-query'
import { CircleArrowUp, ExternalLink, FolderCode, FolderOpen, GitBranch, Play, Plus, RotateCw, ScrollText, SlidersHorizontal, Square, Trash2 } from 'lucide-react'
import { type FormEvent, useId, useState } from 'react'
import { Link } from 'react-router'
import { JobDialog } from '../components/JobDialog'
import { LogDialog } from '../components/LogDialog'
import { Button, Card, Dialog, Empty, Field, IconButton, Loaded, PageHeader, Segmented, Status, useConfirm } from '../components/ui'
import { api, type Job, type Project } from '../lib/api'
import { projectName } from '../lib/format'
import { useAction } from '../lib/hooks'
import { useI18n } from '../lib/i18n'
import { Editor } from './Files'

export function ProjectsPage() {
  const { t } = useI18n()
  const confirm = useConfirm()
  const [adding, setAdding] = useState(false)
  const [removing, setRemoving] = useState<Project | null>(null)
  const [env, setEnv] = useState<Project | null>(null)
  const [logs, setLogs] = useState<Project['containers'][number] | null>(null)
  const [job, setJob] = useState<Job | null>(null)
  const refresh = [['projects'], ['containers']]
  const q = useQuery({ queryKey: ['projects'], queryFn: () => api.get<Project[]>('/projects'), refetchInterval: 5000 })
  const run = useAction(({ p, action }: { p: Project; action: string }) => api.post<Job>(`/projects/${p.name}/${action}`), { refresh, onSuccess: setJob })
  const update = async (p: Project) => {
    if (await confirm({ title: t('project_update_title', { name: p.name }), body: t(p.source === 'git' ? 'project_update_git' : 'project_update_body'), action: t('update') })) run.mutate({ p, action: 'update' })
  }
  const add = <Button icon={Plus} variant="primary" onClick={() => setAdding(true)}>{t('project_add')}</Button>
  return (
    <>
      <PageHeader title={t('nav_projects')} help={t('projects_help')}>{add}</PageHeader>
      <Loaded query={q}>
        {(list) =>
          list.length === 0 ? (
            <Card><Empty icon={FolderCode} title={t('no_projects')}>{t('no_projects_help')}</Empty></Card>
          ) : (
            <div className="grid gap-4 lg:grid-cols-2">
              {list.map((p) => (
                <ProjectCard
                  key={p.name}
                  project={p}
                  busy={run.isPending && run.variables.p.name === p.name}
                  onAction={(action) => (action === 'update' ? void update(p) : run.mutate({ p, action }))}
                  onLogs={setLogs}
                  onEnv={() => setEnv(p)}
                  onRemove={() => setRemoving(p)}
                />
              ))}
            </div>
          )
        }
      </Loaded>
      {adding && <AddDialog onClose={() => setAdding(false)} onStarted={(j) => { setAdding(false); setJob(j) }} />}
      {removing && <RemoveDialog project={removing} onClose={() => setRemoving(null)} onStarted={(j) => { setRemoving(null); setJob(j) }} />}
      {env?.env && <Editor path={env.env} onClose={() => setEnv(null)} />}
      {logs && <LogDialog title={logs.name} path={`/docker/containers/${logs.id}/logs`} onClose={() => setLogs(null)} />}
      {job && <JobDialog key={job.id} job={job} onClose={() => setJob(null)} />}
    </>
  )
}

function ProjectCard({ project: p, busy, onAction, onLogs, onEnv, onRemove }: {
  project: Project
  busy: boolean
  onAction: (action: string) => void
  onLogs: (c: Project['containers'][number]) => void
  onEnv: () => void
  onRemove: () => void
}) {
  const { t } = useI18n()
  const up = p.state !== 'stopped'
  const Icon = p.source === 'git' ? GitBranch : FolderCode
  return (
    <Card className="flex flex-col p-4">
      <div className="flex items-start gap-3">
        <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-raised"><Icon className="size-5 text-brand-ink" /></span>
        <div className="min-w-0 flex-1">
          <h2 className="truncate font-semibold">{p.name}</h2>
          <Status tone={p.state === 'running' ? 'good' : p.state === 'partial' ? 'warn' : 'neutral'}>{t(p.state === 'running' ? 'running' : p.state === 'partial' ? 'app_partial' : 'stopped')}</Status>
        </div>
        {up && p.ports.slice(0, 2).map((port) => (
          <a key={port} href={`http://${location.hostname}:${port}`} target="_blank" rel="noreferrer" className="inline-flex h-9 items-center gap-1.5 rounded-lg border px-3 font-medium">:{port}<ExternalLink className="size-3.5" /></a>
        ))}
      </div>
      <p className="mt-3 truncate text-xs text-muted" title={p.url ?? p.dir}>{p.url ?? p.dir}</p>
      {!p.managed && <p className="mt-1 text-xs text-muted">{t('project_found')}</p>}
      {p.containers.length > 0 && (
        <ul className="mt-3 divide-y border-y">
          {p.containers.map((c) => (
            <li key={c.id} className="flex items-center justify-between gap-2">
              <Status tone={c.state === 'running' ? 'good' : c.state === 'restarting' ? 'bad' : 'neutral'}><span className="break-all">{c.name}</span></Status>
              <IconButton label={`${t('logs')}: ${c.name}`} icon={ScrollText} onClick={() => onLogs(c)} />
            </li>
          ))}
        </ul>
      )}
      <div className="mt-auto -mb-1.5 -ml-2 flex pt-3">
        {up ? (
          <>
            <IconButton label={`${t('restart')}: ${p.name}`} icon={RotateCw} busy={busy} onClick={() => onAction('restart')} />
            <IconButton label={`${t('stop')}: ${p.name}`} icon={Square} disabled={busy} onClick={() => onAction('stop')} />
          </>
        ) : (
          <IconButton label={`${t('start')}: ${p.name}`} icon={Play} busy={busy} onClick={() => onAction('start')} />
        )}
        {p.updatable && <IconButton label={`${t('update')}: ${p.name}`} icon={CircleArrowUp} disabled={busy} onClick={() => onAction('update')} />}
        {p.env && <IconButton label={`${t('project_env')}: ${p.name}`} icon={SlidersHorizontal} onClick={onEnv} />}
        {p.dir && <Link to={`/files?path=${encodeURIComponent(p.dir)}`} aria-label={`${t('nav_files')}: ${p.name}`} title={t('nav_files')} className="inline-grid size-9 place-items-center rounded-lg text-muted hover:bg-raised hover:text-ink"><FolderOpen className="size-4" /></Link>}
        {p.managed && <IconButton label={`${t('uninstall')}: ${p.name}`} icon={Trash2} disabled={busy} onClick={onRemove} />}
      </div>
    </Card>
  )
}

function TextArea({ label, hint, value, onChange, rows, placeholder, required }: { label: string; hint?: string; value: string; onChange: (v: string) => void; rows: number; placeholder?: string; required?: boolean }) {
  const id = useId()
  return (
    <div>
      <label htmlFor={id} className="mb-1.5 block font-medium">{label}</label>
      <textarea id={id} aria-describedby={hint && `${id}-hint`} rows={rows} required={required} placeholder={placeholder} spellCheck={false} autoCapitalize="off" autoCorrect="off" value={value} onChange={(e) => onChange(e.target.value)} className="w-full rounded-lg border bg-surface px-3 py-2 font-mono text-xs placeholder:text-muted" />
      {hint && <p id={`${id}-hint`} className="mt-1.5 text-xs text-muted">{hint}</p>}
    </div>
  )
}

type Source = 'git' | 'folder' | 'compose'

function AddDialog({ onClose, onStarted }: { onClose: () => void; onStarted: (j: Job) => void }) {
  const { t } = useI18n()
  const [source, setSource] = useState<Source>('git')
  const [form, setForm] = useState({ url: '', dir: '', compose: '', env: '', port: '' })
  const [typed, setTyped] = useState<string | null>(null)
  const set = (change: Partial<typeof form>) => setForm({ ...form, ...change })
  // The name follows the address or folder until the owner changes it.
  const name = typed ?? projectName(source === 'git' ? form.url : source === 'folder' ? form.dir : '')
  const add = useAction(() => api.post<Job>('/projects', { ...form, name, source, env: source === 'folder' ? '' : form.env, port: source === 'compose' ? '' : form.port }), { refresh: [['projects']], onSuccess: onStarted })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    add.mutate()
  }
  return (
    <Dialog
      title={t('project_add')}
      onClose={onClose}
      footer={<><Button onClick={onClose}>{t('cancel')}</Button><Button variant="primary" type="submit" form="project" busy={add.isPending}>{t('project_add_start')}</Button></>}
    >
      <form id="project" onSubmit={submit} className="space-y-4">
        <Segmented label={t('project_source')} value={source} onChange={setSource} options={[{ value: 'git', label: 'Git' }, { value: 'folder', label: t('project_folder') }, { value: 'compose', label: 'Compose' }]} />
        <p className="text-muted">{t(`project_help_${source}`)}</p>
        {source === 'git' && <Field label={t('project_url')} type="url" placeholder="https://github.com/user/my-bot" required value={form.url} onChange={(e) => set({ url: e.target.value })} />}
        {source === 'folder' && <Field label={t('project_dir')} placeholder="/home/pi/my-bot" required value={form.dir} onChange={(e) => set({ dir: e.target.value })} />}
        {source === 'compose' && <TextArea label="compose.yml" rows={9} required placeholder={'services:\n  web:\n    image: nginx:alpine\n    restart: unless-stopped\n    ports:\n      - "8090:80"'} value={form.compose} onChange={(compose) => set({ compose })} />}
        <Field label={t('project_name')} hint={t('project_name_hint')} pattern="[a-z0-9][a-z0-9_\-]{0,39}" required value={name} onChange={(e) => setTyped(e.target.value)} />
        {source !== 'folder' && <TextArea label={t('project_env_label')} hint={t('project_env_hint')} rows={3} placeholder={'BOT_TOKEN=...'} value={form.env} onChange={(env) => set({ env })} />}
        {source !== 'compose' && <Field label={t('project_port')} hint={t('project_port_hint')} placeholder="8090:3000" pattern="[0-9]{1,5}(:[0-9]{1,5})?" value={form.port} onChange={(e) => set({ port: e.target.value })} />}
        <p className="text-xs text-muted">{t('project_trust')}</p>
      </form>
    </Dialog>
  )
}

function RemoveDialog({ project, onClose, onStarted }: { project: Project; onClose: () => void; onStarted: (j: Job) => void }) {
  const { t } = useI18n()
  const [purge, setPurge] = useState(false)
  const remove = useAction(() => api.post<Job>(`/projects/${project.name}/remove`, { purge }), { refresh: [['projects']], onSuccess: onStarted })
  return (
    <Dialog
      title={t('uninstall_title', { name: project.name })}
      onClose={onClose}
      footer={<><Button onClick={onClose}>{t('cancel')}</Button><Button variant="danger" busy={remove.isPending} onClick={() => remove.mutate()}>{t('uninstall')}</Button></>}
    >
      <p className="text-muted">{t(project.source === 'folder' ? 'project_remove_folder' : 'project_remove_body')}</p>
      {project.source !== 'folder' && <label className="mt-4 flex items-center gap-2.5"><input type="checkbox" checked={purge} onChange={(e) => setPurge(e.target.checked)} />{t('project_purge')}</label>}
    </Dialog>
  )
}

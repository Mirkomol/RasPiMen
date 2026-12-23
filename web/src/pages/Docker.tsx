import { useQuery } from '@tanstack/react-query'
import { Container as ContainerIcon, Play, RotateCw, ScrollText, Square, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { LogDialog } from '../components/LogDialog'
import { Card, Empty, IconButton, Loaded, PageHeader, Segmented, Status, Table, useConfirm } from '../components/ui'
import { api, type Container, type DockerImage } from '../lib/api'
import { bytes, dateTime, percent } from '../lib/format'
import { useAction } from '../lib/hooks'
import { useI18n } from '../lib/i18n'

export function DockerPage() {
  const { t } = useI18n()
  const [tab, setTab] = useState<'containers' | 'images'>('containers')
  return (
    <>
      <PageHeader title={t('nav_containers')}>
        <Segmented label={t('nav_containers')} value={tab} onChange={setTab} options={[{ value: 'containers', label: t('containers') }, { value: 'images', label: t('images') }]} />
      </PageHeader>
      <Card>{tab === 'containers' ? <Containers /> : <Images />}</Card>
    </>
  )
}

function Containers() {
  const { t } = useI18n()
  const confirm = useConfirm()
  const [logs, setLogs] = useState<Container | null>(null)
  const q = useQuery({ queryKey: ['containers'], queryFn: () => api.get<Container[]>('/docker/containers'), refetchInterval: 4000 })
  const refresh = [['containers'], ['apps']]
  const run = useAction(({ c, action }: { c: Container; action: string }) => api.post(`/docker/containers/${c.id}/${action}`), { refresh, success: t('done') })
  const remove = useAction((c: Container) => api.delete(`/docker/containers/${c.id}`), { refresh, success: t('done') })
  const askRemove = async (c: Container) => {
    if (await confirm({ title: t('container_delete_title', { name: c.name }), body: t('container_delete_body'), action: t('delete'), danger: true })) remove.mutate(c)
  }
  return (
    <>
      <Loaded query={q}>
        {(list) =>
          list.length === 0 ? (
            <Empty icon={ContainerIcon} title={t('no_containers')}>{t('no_containers_help')}</Empty>
          ) : (
            <Table head={<><th>{t('name')}</th><th>{t('status')}</th><th className="text-right! max-sm:hidden">CPU</th><th className="text-right! max-sm:hidden">{t('memory')}</th><th><span className="sr-only">{t('actions')}</span></th></>}>
              {list.map((c) => {
                const running = c.state === 'running'
                const busy = (run.isPending && run.variables.c.id === c.id) || (remove.isPending && remove.variables.id === c.id)
                return (
                  <tr key={c.id}>
                    <td className="max-w-[34vw] sm:max-w-md">
                      <div className="truncate font-medium">{c.name}</div>
                      <div className="truncate text-xs text-muted">
                        {c.image}
                        {c.ports.map((p) => ` · ${p.public}→${p.private}${p.type === 'udp' ? '/udp' : ''}`).join('')}
                      </div>
                    </td>
                    <td>
                      <Status tone={running ? 'good' : c.state === 'restarting' ? 'bad' : 'neutral'}>{running ? t('running') : c.state === 'exited' ? t('stopped') : c.state}</Status>
                      <div className="text-xs whitespace-nowrap text-muted">{c.status}</div>
                    </td>
                    <td className="text-right tabular-nums max-sm:hidden">{running ? percent(c.cpu) : '–'}</td>
                    <td className="text-right whitespace-nowrap tabular-nums max-sm:hidden" title={running && c.memory === 0 ? t('memory_unknown') : undefined}>{c.memory > 0 ? bytes(c.memory) : '–'}</td>
                    <td>
                      <div className="flex justify-end">
                        <IconButton label={`${t('logs')}: ${c.name}`} icon={ScrollText} onClick={() => setLogs(c)} />
                        {running ? (
                          <>
                            <IconButton label={`${t('restart')}: ${c.name}`} icon={RotateCw} busy={busy} onClick={() => run.mutate({ c, action: 'restart' })} />
                            <IconButton label={`${t('stop')}: ${c.name}`} icon={Square} disabled={busy} onClick={() => run.mutate({ c, action: 'stop' })} />
                          </>
                        ) : (
                          <>
                            <IconButton label={`${t('start')}: ${c.name}`} icon={Play} busy={busy} onClick={() => run.mutate({ c, action: c.state === 'paused' ? 'unpause' : 'start' })} />
                            <IconButton label={`${t('delete')}: ${c.name}`} icon={Trash2} disabled={busy} onClick={() => void askRemove(c)} />
                          </>
                        )}
                      </div>
                    </td>
                  </tr>
                )
              })}
            </Table>
          )
        }
      </Loaded>
      {logs && <LogDialog title={logs.name} path={`/docker/containers/${logs.id}/logs`} onClose={() => setLogs(null)} />}
    </>
  )
}

function Images() {
  const { t } = useI18n()
  const confirm = useConfirm()
  const q = useQuery({ queryKey: ['images'], queryFn: () => api.get<DockerImage[]>('/docker/images') })
  const remove = useAction((i: DockerImage) => api.delete(`/docker/images/${i.id}`), { refresh: [['images']], success: t('done') })
  const label = (i: DockerImage) => i.tags[0] ?? i.id.slice(7, 19)
  const ask = async (i: DockerImage) => {
    if (await confirm({ title: t('image_delete_title'), body: t('image_delete_body', { name: label(i) }), action: t('delete'), danger: true })) remove.mutate(i)
  }
  return (
    <Loaded query={q}>
      {(list) =>
        list.length === 0 ? (
          <Empty icon={ContainerIcon} title={t('nothing_found')} />
        ) : (
          <Table head={<><th>{t('image')}</th><th>{t('status')}</th><th className="text-right!">{t('size')}</th><th><span className="sr-only">{t('actions')}</span></th></>}>
            {list.map((i) => (
              <tr key={i.id}>
                <td className="max-w-[38vw] sm:max-w-md"><div className="truncate font-medium">{label(i)}</div><div className="text-xs text-muted">{dateTime(i.created * 1000)}</div></td>
                <td><Status tone={i.inUse ? 'good' : 'neutral'}>{t(i.inUse ? 'image_in_use' : 'image_unused')}</Status></td>
                <td className="text-right whitespace-nowrap tabular-nums">{bytes(i.size)}</td>
                <td className="w-12 text-right"><IconButton label={`${t('delete')}: ${label(i)}`} icon={Trash2} disabled={i.inUse || remove.isPending} onClick={() => void ask(i)} /></td>
              </tr>
            ))}
          </Table>
        )
      }
    </Loaded>
  )
}

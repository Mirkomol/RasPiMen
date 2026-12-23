import { useQuery } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, CircleX, Search } from 'lucide-react'
import { useState } from 'react'
import { Button, Card, Dialog, Empty, IconButton, Input, Loaded, PageHeader, Table } from '../components/ui'
import { api, type Process } from '../lib/api'
import { bytes, percent } from '../lib/format'
import { useAction } from '../lib/hooks'
import { useI18n } from '../lib/i18n'

type Column = 'pid' | 'name' | 'user' | 'cpu' | 'memory'

export function ProcessesPage() {
  const { t } = useI18n()
  const [filter, setFilter] = useState('')
  const [sort, setSort] = useState<{ by: Column; asc: boolean }>({ by: 'cpu', asc: false })
  const [ending, setEnding] = useState<Process | null>(null)
  const q = useQuery({ queryKey: ['processes'], queryFn: () => api.get<Process[]>('/system/processes'), refetchInterval: 3000 })

  const column = (by: Column, label: string, right = false) => (
    <th className={right ? 'text-right!' : by === 'name' ? '' : 'max-sm:hidden'} aria-sort={sort.by === by ? (sort.asc ? 'ascending' : 'descending') : undefined}>
      <button type="button" className="inline-flex items-center gap-1 hover:text-ink" onClick={() => setSort({ by, asc: sort.by === by ? !sort.asc : by === 'name' || by === 'user' })}>
        {label}
        {sort.by === by && (sort.asc ? <ArrowUp className="size-3" /> : <ArrowDown className="size-3" />)}
      </button>
    </th>
  )
  const view = (list: Process[]) => {
    const needle = filter.toLowerCase()
    const { by, asc } = sort
    return list
      .filter((p) => `${p.pid} ${p.name} ${p.command} ${p.user}`.toLowerCase().includes(needle))
      .sort((a, b) => {
        const d = typeof a[by] === 'string' ? String(a[by]).localeCompare(String(b[by])) : Number(a[by]) - Number(b[by])
        return (asc ? d : -d) || b.memory - a.memory
      })
  }
  return (
    <>
      <PageHeader title={t('nav_processes')} help={q.data && t('process_count', { n: q.data.length })}>
        <Input type="search" aria-label={t('search')} placeholder={t('search')} value={filter} onChange={(e) => setFilter(e.target.value)} className="sm:w-64" />
      </PageHeader>
      <Card>
        <Loaded query={q}>
          {(all) => {
            const list = view(all)
            if (list.length === 0) return <Empty icon={Search} title={t('nothing_found')} />
            return (
              <Table head={<>{column('pid', 'PID')}{column('name', t('name'))}{column('user', t('process_user'))}{column('cpu', 'CPU', true)}{column('memory', t('memory'), true)}<th><span className="sr-only">{t('actions')}</span></th></>}>
                {list.map((p) => (
                  <tr key={`${p.pid}-${p.start}`}>
                    <td className="text-muted tabular-nums max-sm:hidden">{p.pid}</td>
                    <td className="max-w-[34vw] sm:max-w-md">
                      <div className="truncate font-medium">{p.name}</div>
                      {p.command && <div className="truncate font-mono text-xs text-muted" title={p.command}>{p.command}</div>}
                    </td>
                    <td className="text-muted max-sm:hidden">{p.user}</td>
                    <td className="text-right tabular-nums">{percent(p.cpu)}</td>
                    <td className="text-right whitespace-nowrap tabular-nums">{bytes(p.memory)}</td>
                    <td className="w-12 text-right">
                      {/* Kernel threads have no command line and cannot be ended. */}
                      {p.command && p.pid > 2 && <IconButton label={`${t('process_end')}: ${p.name}`} icon={CircleX} onClick={() => setEnding(p)} />}
                    </td>
                  </tr>
                ))}
              </Table>
            )
          }}
        </Loaded>
      </Card>
      {ending && <EndDialog process={ending} onClose={() => setEnding(null)} />}
    </>
  )
}

function EndDialog({ process: p, onClose }: { process: Process; onClose: () => void }) {
  const { t } = useI18n()
  const [force, setForce] = useState(false)
  const end = useAction(() => api.post(`/system/processes/${p.pid}/signal`, { start: p.start, force }), { refresh: [['processes']], success: t('done'), onSuccess: onClose })
  return (
    <Dialog
      title={t('process_end_title', { name: p.name })}
      onClose={onClose}
      footer={<><Button onClick={onClose}>{t('cancel')}</Button><Button variant="danger" busy={end.isPending} onClick={() => end.mutate()}>{t('process_end')}</Button></>}
    >
      <p className="text-muted">{t('process_end_body', { pid: p.pid })}</p>
      <label className="mt-4 flex items-center gap-2.5"><input type="checkbox" checked={force} onChange={(e) => setForce(e.target.checked)} />{t('process_force')}</label>
    </Dialog>
  )
}

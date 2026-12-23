import { useQuery } from '@tanstack/react-query'
import { CircleCheck, Download, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { JobDialog } from '../components/JobDialog'
import { Button, Card, Empty, Loaded, PageHeader, Status, Table, useConfirm } from '../components/ui'
import { api, type Job, type Updates } from '../lib/api'
import { dateTime } from '../lib/format'
import { useAction } from '../lib/hooks'
import { useI18n } from '../lib/i18n'

export function UpdatesPage() {
  const { t } = useI18n()
  const confirm = useConfirm()
  const [job, setJob] = useState<Job | null>(null)
  const q = useQuery({ queryKey: ['updates'], queryFn: () => api.get<Updates>('/updates'), staleTime: 60_000 })
  const run = useAction((action: 'refresh' | 'upgrade') => api.post<Job>(`/updates/${action}`), { onSuccess: setJob })
  const count = q.data?.packages.length ?? 0
  const security = q.data?.packages.filter((p) => p.security).length ?? 0
  const upgrade = async () => {
    if (await confirm({ title: t('updates_confirm_title', { n: count }), body: t('updates_confirm_body'), action: t('updates_install') })) run.mutate('upgrade')
  }
  const summary = count > 0 ? `${t('updates_available', { n: count })}${security > 0 ? `, ${t('updates_security', { n: security })}` : ''}` : ''
  return (
    <>
      <PageHeader title={t('nav_updates')} help={q.data && [summary, q.data.checked > 0 && t('updates_checked', { date: dateTime(q.data.checked) })].filter(Boolean).join(' · ')}>
        <Button icon={RefreshCw} busy={run.isPending} onClick={() => run.mutate('refresh')}>{t('updates_check')}</Button>
        {count > 0 && <Button variant="primary" icon={Download} disabled={run.isPending} onClick={() => void upgrade()}>{t('updates_install')}</Button>}
      </PageHeader>
      <Card>
        <Loaded query={q}>
          {({ packages }) =>
            packages.length === 0 ? <Empty icon={CircleCheck} title={t('updates_none')} /> : (
              <Table head={<><th>{t('package')}</th><th>{t('version_current')}</th><th>{t('version_new')}</th><th /></>}>
                {[...packages].sort((a, b) => Number(b.security) - Number(a.security)).map((p) => (
                  <tr key={p.name}><td className="font-medium">{p.name}</td><td className="font-mono text-xs text-muted">{p.current}</td><td className="font-mono text-xs">{p.new}</td><td>{p.security && <Status tone="warn">{t('security')}</Status>}</td></tr>
                ))}
              </Table>
            )
          }
        </Loaded>
      </Card>
      {job && <JobDialog key={job.id} job={job} onClose={() => setJob(null)} />}
    </>
  )
}

import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import type { Job } from '../lib/api'
import { useEvents } from '../lib/hooks'
import { useI18n } from '../lib/i18n'
import { Console } from './LogDialog'
import { Button, Dialog, Status } from './ui'

/** Follows a background job on the Pi. Closing the dialog does not stop it. */
export function JobDialog({ job, onClose }: { job: Job; onClose: () => void }) {
  const { t } = useI18n()
  const client = useQueryClient()
  const [text, setText] = useState('')
  const [state, setState] = useState(job)
  useEvents(`/jobs/${job.id}/stream`, {
    onOpen: () => setText(''),
    on: {
      output: (chunk: string) => setText((old) => old + chunk),
      done: (j: Job) => {
        setState(j)
        void client.invalidateQueries()
      },
    },
  })
  return (
    <Dialog wide title={job.title} onClose={onClose} footer={<Button onClick={onClose}>{t('close')}</Button>}>
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <Status tone={state.status === 'done' ? 'good' : state.status === 'failed' ? 'bad' : 'warn'}>
          {t(state.status === 'done' ? 'done' : state.status === 'failed' ? 'job_failed' : 'job_running')}
          {state.error && `: ${state.error}`}
        </Status>
        {state.status === 'running' && <span className="text-xs text-muted">{t('job_background')}</span>}
      </div>
      <Console text={text} />
    </Dialog>
  )
}

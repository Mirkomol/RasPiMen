import { useQueryClient } from '@tanstack/react-query'
import { createContext, type ReactNode, use, useMemo, useState } from 'react'
import { api, type Sample } from './api'
import { useEvents } from './hooks'

const LIMIT = 300
const Context = createContext<{ samples: Sample[]; connected: boolean }>({ samples: [], connected: true })

/** Keeps the last ten minutes of live samples for the whole app. */
export function MetricsProvider({ children }: { children: ReactNode }) {
  const [samples, setSamples] = useState<Sample[]>([])
  const client = useQueryClient()
  const connected = useEvents('/system/stream', {
    onOpen: () => {
      // Also fills the gap after a lost connection.
      api.get<Sample[]>('/system/history').then(setSamples, () => {})
      void client.invalidateQueries({ queryKey: ['info'] })
    },
    on: { sample: (s: Sample) => setSamples((old) => (old.at(-1)?.t === s.t ? old : [...old.slice(1 - LIMIT), s])) },
  })
  const value = useMemo(() => ({ samples, connected }), [samples, connected])
  return <Context value={value}>{children}</Context>
}

export const useMetrics = () => use(Context)

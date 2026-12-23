import { type QueryKey, useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect, useEffectEvent, useState } from 'react'
import { useToast } from '../components/ui'
import { useI18n } from './i18n'

interface ActionOptions<A, R> {
  refresh?: QueryKey[]
  success?: string
  /** The page shows the error itself, so no toast is needed. */
  quiet?: boolean
  onSuccess?: (result: R, input: A) => void
}

/** A mutation that reports errors as a toast and refreshes related data. */
export function useAction<A = void, R = unknown>(fn: (input: A) => Promise<R>, options: ActionOptions<A, R> = {}) {
  const client = useQueryClient()
  const toast = useToast()
  const { errorText } = useI18n()
  return useMutation({
    mutationFn: fn,
    onSuccess: (result, input) => {
      if (options.success) toast(options.success)
      options.onSuccess?.(result, input)
    },
    onError: (e) => {
      if (!options.quiet) toast(errorText(e), 'error')
    },
    onSettled: () => Promise.all((options.refresh ?? []).map((queryKey) => client.invalidateQueries({ queryKey }))),
  })
}

/**
 * Subscribes to server-sent events. The browser reconnects by itself; the server
 * sends "end" when the stream is complete.
 */
export function useEvents(
  path: string | null,
  handlers: { onOpen?: () => void; onEnd?: (error: string) => void; on: Record<string, (data: never) => void> },
) {
  const [connected, setConnected] = useState(true)
  const names = Object.keys(handlers.on).join()
  const handle = useEffectEvent((name: string, raw: string) => handlers.on[name]?.(JSON.parse(raw) as never))
  const opened = useEffectEvent(() => handlers.onOpen?.())
  const ended = useEffectEvent((error: string) => handlers.onEnd?.(error))
  useEffect(() => {
    if (!path) return
    let source: EventSource
    let timer: number | undefined
    const connect = () => {
      source = new EventSource(`/api${path}`)
      source.onopen = () => {
        setConnected(true)
        opened()
      }
      source.onerror = () => {
        setConnected(false)
        // After an HTTP error the browser gives up, so retry by hand.
        if (source.readyState === EventSource.CLOSED) timer = window.setTimeout(connect, 5000)
      }
      for (const name of names.split(',')) {
        source.addEventListener(name, (e) => handle(name, (e as MessageEvent<string>).data))
      }
      source.addEventListener('end', (e) => {
        source.close()
        ended((JSON.parse((e as MessageEvent<string>).data) as { error: string }).error)
      })
    }
    connect()
    return () => {
      window.clearTimeout(timer)
      source.close()
    }
  }, [path, names])
  return connected
}

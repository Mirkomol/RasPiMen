import { useLayoutEffect, useRef, useState } from 'react'
import { useEvents } from '../lib/hooks'
import { useI18n } from '../lib/i18n'
import { Dialog } from './ui'

const LIMIT = 2000

/** A console that follows new output unless the reader has scrolled up. */
export function Console({ text }: { text: string }) {
  const ref = useRef<HTMLPreElement>(null)
  const follow = useRef(true)
  useLayoutEffect(() => {
    const el = ref.current
    if (el && follow.current) el.scrollTop = el.scrollHeight
  }, [text])
  return (
    <pre
      ref={ref}
      tabIndex={0}
      onScroll={(e) => {
        const el = e.currentTarget
        follow.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40
      }}
      className="h-[60dvh] overflow-auto rounded-xl bg-[#111113] p-4 font-mono text-xs leading-5 break-all whitespace-pre-wrap text-[#e4e4e7]"
    >
      {text}
    </pre>
  )
}

// Containers often colour their logs; the codes would show up as noise.
const stripAnsi = (s: string) => s.replace(/\u001b\[[0-9;?]*[A-Za-z]/g, '')

export function LogDialog({ title, path, onClose }: { title: string; path: string; onClose: () => void }) {
  const { t } = useI18n()
  const [lines, setLines] = useState<string[]>([])
  const [error, setError] = useState('')
  useEvents(path, {
    onOpen: () => setLines([]), // the server repeats the last lines after a reconnect
    onEnd: setError,
    on: { line: (l: string) => setLines((old) => [...old.slice(1 - LIMIT), stripAnsi(l)]) },
  })
  return (
    <Dialog wide title={`${t('logs')}: ${title}`} onClose={onClose}>
      <Console text={lines.join('\n')} />
      {error && <p className="mt-3 text-bad">{error}</p>}
    </Dialog>
  )
}

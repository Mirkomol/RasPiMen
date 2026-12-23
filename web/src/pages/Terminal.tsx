import '@xterm/xterm/css/xterm.css'
import { FitAddon } from '@xterm/addon-fit'
import { Terminal } from '@xterm/xterm'
import { RotateCw } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Button, PageHeader } from '../components/ui'
import { useI18n } from '../lib/i18n'

export default function TerminalPage() {
  const { t } = useI18n()
  const box = useRef<HTMLDivElement>(null)
  const [session, setSession] = useState(0)
  const [closed, setClosed] = useState(false)
  useEffect(() => {
    const el = box.current
    if (!el) return
    setClosed(false)
    const term = new Terminal({
      cursorBlink: true,
      fontFamily: "'Geist Mono Variable', ui-monospace, monospace",
      fontSize: 13,
      theme: { background: '#111113', foreground: '#e4e4e7', cursor: '#f386ad', selectionBackground: '#3f3f46' },
    })
    const fit = new FitAddon()
    term.loadAddon(fit)
    term.open(el)
    fit.fit()
    const ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/api/terminal`)
    ws.binaryType = 'arraybuffer'
    const resize = () => {
      fit.fit()
      if (ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ cols: term.cols, rows: term.rows }))
    }
    const encoder = new TextEncoder()
    ws.onopen = () => {
      resize()
      term.focus()
    }
    ws.onmessage = (e) => term.write(new Uint8Array(e.data as ArrayBuffer))
    ws.onclose = () => setClosed(true)
    term.onData((d) => ws.readyState === WebSocket.OPEN && ws.send(encoder.encode(d)))
    const watcher = new ResizeObserver(resize)
    watcher.observe(el)
    return () => {
      watcher.disconnect()
      ws.onclose = null
      ws.close()
      term.dispose()
    }
  }, [session])
  return (
    <>
      <PageHeader title={t('nav_terminal')} help={closed ? t('terminal_closed') : undefined}>
        <Button icon={RotateCw} onClick={() => setSession(session + 1)}>{t('terminal_new')}</Button>
      </PageHeader>
      <div className="rounded-xl border bg-[#111113] p-3">
        <div ref={box} className="h-[calc(100dvh-12rem)] min-h-64" />
      </div>
    </>
  )
}

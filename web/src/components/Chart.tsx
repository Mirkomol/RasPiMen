import { ChartLine, Table2 } from 'lucide-react'
import { type KeyboardEvent, type PointerEvent, useCallback, useState } from 'react'
import { clock } from '../lib/format'
import { useI18n } from '../lib/i18n'
import { Card, IconButton } from './ui'

export interface Series {
  label: string
  color: string
  values: (number | null)[]
}

interface Props {
  title: string
  value: string
  detail?: string
  times: number[]
  series: Series[]
  max: number
  format: (n: number) => string
  seconds?: boolean
}

const HEIGHT = 132
const TOP = 8
const BOTTOM = 20

/** Splits a series at missing values, so gaps are not drawn as data. */
export function segments(values: (number | null)[]): [number, number][][] {
  const out: [number, number][][] = []
  let current: [number, number][] = []
  values.forEach((v, i) => {
    if (v === null) {
      if (current.length) out.push(current)
      current = []
    } else current.push([i, v])
  })
  if (current.length) out.push(current)
  return out
}

export function Chart({ title, value, detail, times, series, max, format, seconds }: Props) {
  const { t } = useI18n()
  const [width, setWidth] = useState(0)
  const [hover, setHover] = useState<number | null>(null)
  const [table, setTable] = useState(false)
  // A ref callback, because the chart area appears only once there is data.
  const box = useCallback((el: HTMLDivElement) => {
    const watcher = new ResizeObserver(([e]) => setWidth(e?.contentRect.width ?? 0))
    watcher.observe(el)
    return () => watcher.disconnect()
  }, [])

  const first = times[0] ?? 0
  const span = Math.max(1, (times.at(-1) ?? 0) - first)
  const x = (i: number) => (((times[i] ?? first) - first) / span) * width
  const y = (v: number) => TOP + (1 - Math.min(v, max) / max) * (HEIGHT - TOP - BOTTOM)
  const active = hover === null ? null : Math.min(hover, times.length - 1)

  const nearest = (e: PointerEvent<SVGSVGElement>) => {
    const at = first + ((e.clientX - e.currentTarget.getBoundingClientRect().left) / Math.max(1, width)) * span
    let best = 0
    times.forEach((time, i) => {
      if (Math.abs(time - at) < Math.abs((times[best] ?? 0) - at)) best = i
    })
    setHover(best)
  }
  const onKey = (e: KeyboardEvent) => {
    const step = { ArrowLeft: -1, ArrowRight: 1 }[e.key]
    if (!step) return
    e.preventDefault()
    setHover(Math.max(0, Math.min(times.length - 1, (active ?? times.length - 1) + step)))
  }
  const rows = times.map((_, i) => i).filter((i) => (times.length - 1 - i) % Math.ceil(times.length / 12) === 0)

  return (
    <Card className="p-4">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <h2 className="text-muted">{title}</h2>
          <p className="mt-0.5 truncate text-xl font-semibold tracking-tight">
            {value} {detail && <span className="text-sm font-normal tracking-normal text-muted">{detail}</span>}
          </p>
        </div>
        <IconButton label={t(table ? 'show_chart' : 'show_table')} icon={table ? ChartLine : Table2} onClick={() => setTable(!table)} className="-mt-1 -mr-1" />
      </div>
      {series.length > 1 && (
        <ul className="mt-1 flex gap-4 text-xs text-muted">
          {series.map((s) => (
            <li key={s.label} className="flex items-center gap-1.5">
              <span className="h-0.5 w-3 rounded-full" style={{ background: s.color }} />
              {s.label}
            </li>
          ))}
        </ul>
      )}
      {times.length < 2 ? (
        <div className="grid h-[132px] place-items-center text-muted">{t('no_data_yet')}</div>
      ) : table ? (
        <div className="mt-2 max-h-40 overflow-auto">
          <table className="w-full text-right text-xs tabular-nums [&_td]:py-1 [&_th]:py-1 [&_th]:font-medium [&_th]:text-muted">
            <thead>
              <tr>
                <th className="text-left">{t('time')}</th>
                {series.map((s) => <th key={s.label}>{s.label}</th>)}
              </tr>
            </thead>
            <tbody>
              {rows.map((i) => (
                <tr key={times[i]}>
                  <td className="text-left text-muted">{clock(times[i] ?? 0, seconds)}</td>
                  {series.map((s) => <td key={s.label}>{s.values[i] == null ? '–' : format(s.values[i])}</td>)}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <div ref={box} className="relative mt-2">
          <svg
            width={width}
            height={HEIGHT}
            role="img"
            aria-label={`${title}: ${value}`}
            tabIndex={0}
            className="block touch-pan-y"
            onPointerMove={nearest}
            onPointerDown={nearest}
            onPointerLeave={() => setHover(null)}
            onBlur={() => setHover(null)}
            onKeyDown={onKey}
          >
            {[0, 0.5, 1].map((f) => <line key={f} x1={0} x2={width} y1={y(max * f)} y2={y(max * f)} className="stroke-line" />)}
            <text x={0} y={HEIGHT - 4} className="fill-muted text-[10px]">{clock(first)}</text>
            <text x={width} y={HEIGHT - 4} textAnchor="end" className="fill-muted text-[10px]">{clock(times.at(-1) ?? 0)}</text>
            {series.map((s) =>
              segments(s.values).map((part) => {
                const line = part.map(([i, v]) => `${x(i).toFixed(1)},${y(v).toFixed(1)}`).join('L')
                const start = part[0]?.[0] ?? 0
                return (
                  <g key={`${s.label}-${start}`}>
                    {series.length === 1 && (
                      <path d={`M${x(start)},${y(0)}L${line}L${x(part.at(-1)?.[0] ?? 0)},${y(0)}Z`} fill={s.color} opacity={0.1} />
                    )}
                    <path d={`M${line}`} fill="none" stroke={s.color} strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />
                  </g>
                )
              }),
            )}
            {/* Above the data, with a halo, so that lines never hide the scale. */}
            {[0.5, 1].map((f) => (
              <text key={f} x={0} y={y(max * f) + 11} className="fill-muted stroke-surface text-[10px] [paint-order:stroke]" strokeWidth={3}>
                {format(max * f)}
              </text>
            ))}
            {active !== null && (
              <g>
                <line x1={x(active)} x2={x(active)} y1={TOP} y2={HEIGHT - BOTTOM} className="stroke-muted" />
                {series.map((s) => {
                  const v = s.values[active]
                  return v == null ? null : <circle key={s.label} cx={x(active)} cy={y(v)} r={4} fill={s.color} className="stroke-surface" strokeWidth={2} />
                })}
              </g>
            )}
          </svg>
          {active !== null && (
            <div
              className="pointer-events-none absolute top-0 z-10 rounded-lg border bg-surface px-2.5 py-1.5 text-xs whitespace-nowrap shadow-lg"
              style={x(active) > width / 2 ? { right: width - x(active) + 10 } : { left: x(active) + 10 }}
            >
              <p className="text-muted">{clock(times[active] ?? 0, seconds)}</p>
              {series.map((s) => (
                <p key={s.label} className="flex items-center gap-1.5">
                  <span className="h-0.5 w-2.5 rounded-full" style={{ background: s.color }} />
                  <strong className="font-semibold tabular-nums">{s.values[active] == null ? '–' : format(s.values[active])}</strong>
                  <span className="text-muted">{s.label}</span>
                </p>
              ))}
            </div>
          )}
        </div>
      )}
    </Card>
  )
}

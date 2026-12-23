import { useQuery } from '@tanstack/react-query'
import { type ReactNode, useState } from 'react'
import { Link } from 'react-router'
import { Chart } from '../components/Chart'
import { Card, CardTitle, Loaded, Meter, Notice, PageHeader, Segmented, Status, Table } from '../components/ui'
import { api, type Container, type Process, type Sample, type SystemInfo } from '../lib/api'
import { bytes, duration, niceMax, percent, rate } from '../lib/format'
import { useI18n } from '../lib/i18n'
import { useMetrics } from '../lib/metrics'

export function OverviewPage() {
  const { t, lang } = useI18n()
  const [span, setSpan] = useState<'live' | 'day'>('live')
  const live = useMetrics().samples
  const info = useQuery({ queryKey: ['info'], queryFn: () => api.get<SystemInfo>('/system/info'), refetchInterval: 30_000 })
  const day = useQuery({
    queryKey: ['history'],
    queryFn: () => api.get<Sample[]>('/system/history?span=day'),
    enabled: span === 'day',
    refetchInterval: 60_000,
  })
  return (
    <Loaded query={info}>
      {(i) => (
        <>
          <PageHeader title={i.hostname} help={[i.model, i.os, `${t('uptime')}: ${duration(i.uptimeSeconds, lang)}`].filter(Boolean).join(' · ')}>
            <Segmented label={t('time')} value={span} onChange={setSpan} options={[{ value: 'live', label: t('span_live') }, { value: 'day', label: t('span_day') }]} />
          </PageHeader>
          <Warnings info={i} />
          <Charts samples={span === 'live' ? live : (day.data ?? [])} now={live.at(-1)} seconds={span === 'live'} />
          <div className="mt-4 grid gap-4 lg:grid-cols-2">
            <Storage info={i} />
            <Containers />
          </div>
          <TopProcesses />
        </>
      )}
    </Loaded>
  )
}

function Warnings({ info }: { info: SystemInfo }) {
  const { t } = useI18n()
  const th = info.throttle
  const list: [boolean | undefined, 'warn' | 'bad', ReactNode][] = [
    [th?.underVoltage, 'bad', t('warn_voltage')],
    [th?.throttled, 'bad', t('warn_throttled')],
    [th && !th.underVoltage && th.underVoltagePast, 'warn', t('warn_voltage_past')] as [boolean, 'warn', string],
    [info.rebootRequired, 'warn', t('warn_reboot')],
  ]
  const shown = list.filter(([on]) => on)
  if (shown.length === 0) return null
  return <div className="mb-4 grid gap-2">{shown.map(([, tone, text]) => <Notice key={String(text)} tone={tone}>{text}</Notice>)}</div>
}

function Charts({ samples, now, seconds }: { samples: Sample[]; now?: Sample; seconds: boolean }) {
  const { t } = useI18n()
  const times = samples.map((s) => s.t)
  const blue = 'var(--series-1)'
  const orange = 'var(--series-2)'
  const peak = (a: keyof Sample, b: keyof Sample) => niceMax(Math.max(10 * 1024, ...samples.map((s) => Math.max(Number(s[a]), Number(s[b])))))
  const memTotal = now?.memTotal || 1
  const fan = now?.fanRpm == null ? undefined : now.fanRpm > 0 ? t('fan_rpm', { rpm: now.fanRpm }) : t('fan_off')
  const common = { times, seconds }
  return (
    <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
      <Chart {...common} title={t('cpu')} value={now ? percent(now.cpu) : '–'} detail={now && t('load_avg', { load: now.load1.toFixed(2) })} max={100} format={percent} series={[{ label: t('cpu'), color: blue, values: samples.map((s) => s.cpu) }]} />
      <Chart {...common} title={t('memory')} value={now ? bytes(now.memUsed) : '–'} detail={now && t('of_total', { total: bytes(memTotal) })} max={memTotal} format={bytes} series={[{ label: t('memory'), color: blue, values: samples.map((s) => s.memUsed) }]} />
      {now?.temp != null && <Chart {...common} title={t('temperature')} value={`${now.temp.toFixed(1)}°C`} detail={fan} max={100} format={(n) => `${Math.round(n)}°C`} series={[{ label: t('temperature'), color: blue, values: samples.map((s) => s.temp) }]} />}
      <Chart {...common} title={t('network_traffic')} value={now ? rate(now.netRx + now.netTx) : '–'} max={peak('netRx', 'netTx')} format={rate} series={[{ label: t('received'), color: blue, values: samples.map((s) => s.netRx) }, { label: t('sent'), color: orange, values: samples.map((s) => s.netTx) }]} />
      <Chart {...common} title={t('disk_activity')} value={now ? rate(now.diskRead + now.diskWrite) : '–'} max={peak('diskRead', 'diskWrite')} format={rate} series={[{ label: t('read'), color: blue, values: samples.map((s) => s.diskRead) }, { label: t('written'), color: orange, values: samples.map((s) => s.diskWrite) }]} />
      <Cores cores={now?.cores ?? []} />
    </div>
  )
}

function Cores({ cores }: { cores: number[] }) {
  const { t } = useI18n()
  return (
    <Card className="p-4">
      <h2 className="text-muted">{t('cpu_cores')}</h2>
      <ul className="mt-4 space-y-4">
        {cores.map((v, i) => (
          <li key={i}>
            <div className="mb-1.5 flex justify-between"><span>CPU {i}</span><span className="tabular-nums text-muted">{percent(v)}</span></div>
            <Meter value={v} label={`CPU ${i}`} />
          </li>
        ))}
      </ul>
    </Card>
  )
}

function Storage({ info }: { info: SystemInfo }) {
  const { t } = useI18n()
  return (
    <Card>
      <CardTitle>{t('storage')}</CardTitle>
      <ul className="space-y-4 px-4 pt-1 pb-4">
        {info.disks.map((d) => {
          const used = (d.used / Math.max(1, d.used + d.free)) * 100
          return (
            <li key={d.device}>
              <div className="mb-1.5 flex justify-between gap-3">
                <span className="truncate font-mono text-xs leading-5" title={`${d.device} (${d.fsType})`}>{d.mount}</span>
                <span className="whitespace-nowrap text-muted">{bytes(d.used)} · {t('free_space', { size: bytes(d.free) })}</span>
              </div>
              <Meter value={used} label={d.mount} />
            </li>
          )
        })}
      </ul>
    </Card>
  )
}

function Containers() {
  const { t } = useI18n()
  const q = useQuery({ queryKey: ['containers'], queryFn: () => api.get<Container[]>('/docker/containers'), refetchInterval: 10_000 })
  return (
    <Card>
      <CardTitle action={<Link to="/docker" className="text-muted hover:text-ink">{t('see_all')}</Link>}>{t('containers')}</CardTitle>
      <Loaded query={q}>
        {(list) =>
          list.length === 0 ? (
            <p className="px-4 pt-1 pb-4 text-muted">{t('no_containers')}. {t('no_containers_help')}</p>
          ) : (
            <ul className="px-4 pt-1 pb-3">
              {list.slice(0, 6).map((c) => (
                <li key={c.id} className="flex items-center justify-between gap-3 py-1.5">
                  <span className="truncate">{c.name}</span>
                  <Status tone={c.state === 'running' ? 'good' : 'neutral'}>{t(c.state === 'running' ? 'running' : 'stopped')}</Status>
                </li>
              ))}
            </ul>
          )
        }
      </Loaded>
    </Card>
  )
}

function TopProcesses() {
  const { t } = useI18n()
  const q = useQuery({ queryKey: ['processes'], queryFn: () => api.get<Process[]>('/system/processes'), refetchInterval: 5000 })
  return (
    <Card className="mt-4">
      <CardTitle action={<Link to="/processes" className="text-muted hover:text-ink">{t('see_all')}</Link>}>{t('top_processes')}</CardTitle>
      <Loaded query={q}>
        {(list) => (
          <Table head={<><th>{t('name')}</th><th>{t('process_user')}</th><th className="text-right!">CPU</th><th className="text-right!">{t('memory')}</th></>}>
            {[...list].sort((a, b) => b.cpu - a.cpu || b.memory - a.memory).slice(0, 5).map((p) => (
              <tr key={p.pid}>
                <td className="max-w-64 truncate" title={p.command}>{p.name}</td>
                <td className="text-muted">{p.user}</td>
                <td className="text-right tabular-nums">{percent(p.cpu)}</td>
                <td className="text-right whitespace-nowrap tabular-nums">{bytes(p.memory)}</td>
              </tr>
            ))}
          </Table>
        )}
      </Loaded>
    </Card>
  )
}

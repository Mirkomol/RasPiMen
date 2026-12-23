import { useQuery } from '@tanstack/react-query'
import { Copy, Lock, Search, Wifi as WifiIcon } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { Button, Card, CardTitle, Dialog, Empty, Field, IconButton, Loaded, Notice, PageHeader, Status, useToast } from '../components/ui'
import { api, type NetworkInfo, type Wifi } from '../lib/api'
import { useAction } from '../lib/hooks'
import { useI18n } from '../lib/i18n'

type Interface = NetworkInfo['status']['interfaces'][number]

export function NetworkPage() {
  const { t } = useI18n()
  const q = useQuery({ queryKey: ['network'], queryFn: () => api.get<NetworkInfo>('/network'), refetchInterval: 15_000 })
  return (
    <>
      <PageHeader title={t('nav_network')} />
      <Loaded query={q}>
        {(n) => {
          const physical = n.status.interfaces.filter((i) => i.physical)
          const virtual = n.status.interfaces.filter((i) => !i.physical)
          return (
            <div className="grid items-start gap-4 lg:grid-cols-2">
              <Addresses info={n} />
              <Remote info={n} />
              <Card>
                <CardTitle>{t('interfaces')}</CardTitle>
                <InterfaceList list={physical} />
                {virtual.length > 0 && <details className="border-t"><summary className="px-4 py-3 text-muted">{t('virtual_interfaces')} ({virtual.length})</summary><InterfaceList list={virtual} /></details>}
              </Card>
              {physical.some((i) => i.wifi) && <WifiCard />}
            </div>
          )
        }}
      </Loaded>
    </>
  )
}

function InterfaceList({ list }: { list: Interface[] }) {
  const { t } = useI18n()
  return (
    <ul className="px-4 pb-3">
      {list.map((i) => (
        <li key={i.name} className="flex items-start justify-between gap-3 py-2">
          <div className="min-w-0"><p className="font-medium">{i.name}</p>{i.ips.map((ip) => <p key={ip} className="font-mono text-xs break-all text-muted">{ip}</p>)}</div>
          <Status tone={i.up ? 'good' : 'neutral'}>{t(i.up ? 'connected' : 'not_connected')}</Status>
        </li>
      ))}
    </ul>
  )
}

function Addresses({ info }: { info: NetworkInfo }) {
  const { t } = useI18n()
  const { hostname, interfaces, tailscale: ts } = info.status
  const local = [`${hostname}.local`, ...interfaces.filter((i) => i.physical).flatMap((i) => i.ips.filter((ip) => ip.includes('.')))]
  const remote = ts.https ? [`https://${ts.dnsName}`] : ts.state === 'Running' && ts.dnsName ? [`http://${ts.dnsName}:${info.port}`] : []
  return (
    <Card>
      <CardTitle>{t('addresses')}</CardTitle>
      <div className="space-y-3 px-4 pb-4">
        <UrlGroup label={t('address_local')} urls={local.map((h) => `http://${h}:${info.port}`)} />
        {remote.length > 0 && <UrlGroup label={t('address_tailscale')} urls={remote} />}
      </div>
    </Card>
  )
}

function UrlGroup({ label, urls }: { label: string; urls: string[] }) {
  const { t } = useI18n()
  const toast = useToast()
  const copy = async (url: string) => {
    // navigator.clipboard exists only on HTTPS; the text can still be selected.
    await navigator.clipboard?.writeText(url)
    toast(t('copied'))
  }
  return (
    <div>
      <p className="mb-1 text-muted">{label}</p>
      {urls.map((u) => (
        <div key={u} className="flex min-h-9 items-center justify-between gap-2"><code className="font-mono text-xs break-all select-all">{u}</code>{window.isSecureContext && <IconButton label={`${t('copy')}: ${u}`} icon={Copy} onClick={() => void copy(u)} />}</div>
      ))}
    </div>
  )
}

function Remote({ info }: { info: NetworkInfo }) {
  const { t } = useI18n()
  const ts = info.status.tailscale
  const https = useAction((enabled: boolean) => api.post('/network/https', { enabled }), { refresh: [['network']], success: t('done') })
  const on = ts.state === 'Running'
  return (
    <Card>
      <CardTitle action={<Status tone={on ? 'good' : 'neutral'}>{t(on ? 'connected' : 'not_connected')}</Status>}>{t('remote_title')}</CardTitle>
      <div className="px-4 pb-4">
        {!ts.installed ? (
          <p className="text-muted">{t('remote_missing')} <a className="text-ink underline" href="https://tailscale.com/download/linux" target="_blank" rel="noreferrer">tailscale.com</a></p>
        ) : !on ? (
          <p className="text-muted">{t('remote_stopped')}</p>
        ) : (
          <>
            <p className="font-medium">{t('remote_https')}</p>
            <p className="mt-1 mb-4 text-muted">{t('remote_https_help')}</p>
            <Button icon={Lock} variant={ts.https ? 'secondary' : 'primary'} busy={https.isPending} onClick={() => https.mutate(!ts.https)}>{t(ts.https ? 'turn_off' : 'turn_on')}</Button>
          </>
        )}
      </div>
    </Card>
  )
}

function WifiCard() {
  const { t } = useI18n()
  const [target, setTarget] = useState<Wifi | null>(null)
  const q = useQuery({ queryKey: ['wifi'], queryFn: () => api.get<Wifi[]>('/network/wifi'), enabled: false })
  return (
    <Card>
      <CardTitle action={<Button icon={Search} busy={q.isFetching} onClick={() => void q.refetch()}>{t('wifi_scan')}</Button>}>{t('wifi')}</CardTitle>
      {(q.data || q.error) && (
        <Loaded query={q}>
          {(list) =>
            list.length === 0 ? <Empty icon={WifiIcon} title={t('nothing_found')} /> : (
              <ul className="px-4 pb-3">
                {list.map((w) => (
                  <li key={w.ssid} className="flex min-h-12 items-center justify-between gap-3">
                    <div className="min-w-0"><p className="truncate font-medium">{w.ssid}</p><p className="text-xs text-muted">{w.signal}% · {w.security || t('wifi_open')}</p></div>
                    {w.active ? <Status tone="good">{t('connected')}</Status> : <Button onClick={() => setTarget(w)}>{t('wifi_connect')}</Button>}
                  </li>
                ))}
              </ul>
            )
          }
        </Loaded>
      )}
      {target && <WifiDialog network={target} onClose={() => setTarget(null)} />}
    </Card>
  )
}

function WifiDialog({ network, onClose }: { network: Wifi; onClose: () => void }) {
  const { t } = useI18n()
  const [password, setPassword] = useState('')
  const connect = useAction(() => api.post('/network/wifi', { ssid: network.ssid, password }), { refresh: [['network'], ['wifi']], success: t('connected'), onSuccess: onClose })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    connect.mutate()
  }
  return (
    <Dialog title={t('wifi_connect_title', { name: network.ssid })} onClose={onClose} footer={<><Button onClick={onClose}>{t('cancel')}</Button><Button type="submit" form="wifi" variant="primary" busy={connect.isPending}>{t('wifi_connect')}</Button></>}>
      <form id="wifi" onSubmit={submit} className="space-y-4">
        <Notice>{t('wifi_warning')}</Notice>
        {network.security && <Field label={t('password')} type="password" value={password} onChange={(e) => setPassword(e.target.value)} minLength={8} autoComplete="off" required autoFocus />}
      </form>
    </Dialog>
  )
}

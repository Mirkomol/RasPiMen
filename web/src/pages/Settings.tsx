import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, LogOut, Power, RotateCw } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { Button, Card, CardTitle, Field, Notice, PageHeader, Segmented, useConfirm, useToast } from '../components/ui'
import { api, type AuthStatus, type Telegram } from '../lib/api'
import { useAction } from '../lib/hooks'
import { useI18n } from '../lib/i18n'
import { setTheme, useTheme } from '../lib/theme'

export function SettingsPage() {
  const { t, lang, setLang } = useI18n()
  const theme = useTheme()
  const confirm = useConfirm()
  const version = useQueryClient().getQueryData<AuthStatus>(['auth'])?.version
  const logout = useAction(() => api.post('/auth/logout'), { refresh: [['auth']] })
  const power = useAction((action: 'reboot' | 'poweroff') => api.post('/system/power', { action }), { success: t('power_sent') })
  const ask = async (action: 'reboot' | 'poweroff') => {
    const off = action === 'poweroff'
    if (await confirm({ title: t(off ? 'shutdown_title' : 'reboot_title'), body: t(off ? 'shutdown_body' : 'reboot_body'), action: t(off ? 'shutdown' : 'reboot'), danger: true })) power.mutate(action)
  }
  return (
    <>
      <PageHeader title={t('nav_settings')}><Button icon={LogOut} busy={logout.isPending} onClick={() => logout.mutate()}>{t('logout')}</Button></PageHeader>
      <div className="grid items-start gap-4 lg:grid-cols-2">
        <Card className="space-y-5 p-4">
          <div>
            <h2 className="mb-2 font-medium">{t('language')}</h2>
            <Segmented label={t('language')} value={lang} onChange={setLang} options={[{ value: 'uz', label: 'Özbekcha' }, { value: 'en', label: 'English' }]} />
          </div>
          <div>
            <h2 className="mb-2 font-medium">{t('theme')}</h2>
            <Segmented label={t('theme')} value={theme} onChange={setTheme} options={[{ value: 'system', label: t('theme_system') }, { value: 'light', label: t('theme_light') }, { value: 'dark', label: t('theme_dark') }]} />
          </div>
        </Card>
        <Card>
          <CardTitle>{t('power')}</CardTitle>
          <div className="flex flex-wrap gap-2 px-4 pt-1 pb-4">
            <Button icon={RotateCw} busy={power.isPending} onClick={() => void ask('reboot')}>{t('reboot')}</Button>
            <Button icon={Power} disabled={power.isPending} onClick={() => void ask('poweroff')}>{t('shutdown')}</Button>
          </div>
        </Card>
        <TelegramCard />
        <PasswordCard />
        <Card>
          <CardTitle>{t('about')}</CardTitle>
          <p className="px-4 pb-4 text-muted">RasPiMen {version} · <a className="text-ink underline" href="https://github.com/Mirkomol/RasPiMen" target="_blank" rel="noreferrer">GitHub</a></p>
        </Card>
      </div>
    </>
  )
}

function TelegramCard() {
  const { t, lang } = useI18n()
  const confirm = useConfirm()
  const [token, setToken] = useState('')
  // Pairing happens in Telegram, so the page has to ask until it is done.
  const { data: bot } = useQuery({
    queryKey: ['telegram'],
    queryFn: () => api.get<Telegram>('/telegram'),
    refetchInterval: (q) => (q.state.data?.connected && !q.state.data.paired ? 2000 : 15000),
  })
  const refresh = [['telegram']]
  const connect = useAction(() => api.post('/telegram', { token, lang }), { refresh, onSuccess: () => setToken('') })
  const disconnect = useAction(() => api.delete('/telegram'), { refresh })
  const report = useAction((time: string) => api.put('/telegram/report', { time }), { refresh, success: t('saved') })
  const ask = async () => {
    if (await confirm({ title: t('tg_disconnect_title'), body: t('tg_disconnect_body'), action: t('tg_disconnect'), danger: true })) disconnect.mutate()
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    connect.mutate()
  }
  const link = 'inline-flex h-9 items-center gap-2 rounded-lg border px-3 font-medium'
  return (
    <Card>
      <CardTitle>{t('tg_title')}</CardTitle>
      <div className="space-y-4 px-4 pb-4">
        <p className="text-muted">{t('tg_help')}</p>
        {bot && !bot.connected && (
          <form onSubmit={submit} className="space-y-4">
            <p>{t('tg_step')}</p>
            <a className={link} href="https://t.me/BotFather" target="_blank" rel="noreferrer"><ExternalLink className="size-4" />{t('tg_open_botfather')}</a>
            <Field label={t('tg_token')} type="password" autoComplete="off" required value={token} onChange={(e) => setToken(e.target.value)} />
            <Button type="submit" variant="primary" busy={connect.isPending}>{t('tg_connect')}</Button>
          </form>
        )}
        {bot?.connected && (
          <>
            {bot.error && <Notice>{t(`tg_error_${bot.error}`)}</Notice>}
            <p>{t(bot.paired ? 'tg_ready' : 'tg_pair', { name: bot.username })}</p>
            {bot.paired && <ReportTime key={bot.report} value={bot.report} busy={report.isPending} onSave={(time) => report.mutate(time)} />}
            <div className="flex flex-wrap gap-2">
              <a className={link} href={bot.link ?? `https://t.me/${bot.username}`} target="_blank" rel="noreferrer"><ExternalLink className="size-4" />{t('tg_open_bot')}</a>
              <Button busy={disconnect.isPending} onClick={() => void ask()}>{t('tg_disconnect')}</Button>
            </div>
          </>
        )}
      </div>
    </Card>
  )
}

function ReportTime({ value, busy, onSave }: { value: string; busy: boolean; onSave: (time: string) => void }) {
  const { t } = useI18n()
  const on = value !== 'off'
  const [time, setTime] = useState(on ? value : '08:00')
  return (
    <div className="flex min-h-9 flex-wrap items-center gap-3">
      <label className="flex items-center gap-2.5 font-medium"><input type="checkbox" checked={on} disabled={busy} onChange={(e) => onSave(e.target.checked ? time : 'off')} />{t('tg_report')}</label>
      {on && <input type="time" aria-label={t('tg_report_time')} title={t('tg_report_time')} required value={time} onChange={(e) => setTime(e.target.value)} className="h-9 rounded-lg border bg-surface px-3" />}
      {on && time !== value && <Button busy={busy} disabled={!time} onClick={() => onSave(time)}>{t('save')}</Button>}
    </div>
  )
}

function PasswordCard() {
  const { t } = useI18n()
  const toast = useToast()
  const empty = { current: '', next: '', repeat: '' }
  const [form, setForm] = useState(empty)
  const change = useAction(() => api.post('/auth/password', { current: form.current, next: form.next }), { success: t('saved'), onSuccess: () => setForm(empty) })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (form.next !== form.repeat) toast(t('password_mismatch'), 'error')
    else change.mutate()
  }
  return (
    <Card>
      <CardTitle>{t('password_change')}</CardTitle>
      <form onSubmit={submit} className="space-y-4 px-4 pb-4">
        <p className="text-muted">{t('password_change_help')}</p>
        <Field label={t('password_current')} type="password" autoComplete="current-password" required value={form.current} onChange={(e) => setForm({ ...form, current: e.target.value })} />
        <Field label={t('password_new')} type="password" autoComplete="new-password" minLength={10} hint={t('password_hint')} required value={form.next} onChange={(e) => setForm({ ...form, next: e.target.value })} />
        <Field label={t('password_repeat')} type="password" autoComplete="new-password" required value={form.repeat} onChange={(e) => setForm({ ...form, repeat: e.target.value })} />
        <Button type="submit" variant="primary" busy={change.isPending}>{t('save')}</Button>
      </form>
    </Card>
  )
}

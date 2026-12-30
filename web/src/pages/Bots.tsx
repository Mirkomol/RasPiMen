import { useQuery } from '@tanstack/react-query'
import { BriefcaseBusiness, CodeXml, ExternalLink, Inbox, type LucideIcon, MessageCircleQuestionMark, Pencil, Plus, Power, ShieldCheck, Trash2, X } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { JobDialog } from '../components/JobDialog'
import { Button, Card, Dialog, Field, IconButton, Input, Loaded, Notice, PageHeader, Status, TextArea, useConfirm } from '../components/ui'
import { api, type BotSettings, type Chatbot, type Container, type Job, type Keeper } from '../lib/api'
import { useAction } from '../lib/hooks'
import { useI18n } from '../lib/i18n'
import type { MessageKey } from '../lib/messages'
import { AddDialog, ProjectGrid } from './Projects'

type Kind = 'faq' | 'mailbox' | 'business'
type Choice = Kind | 'keeper' | 'code'
const kinds: [Choice, LucideIcon][] = [['faq', MessageCircleQuestionMark], ['mailbox', Inbox], ['business', BriefcaseBusiness], ['keeper', ShieldCheck], ['code', CodeXml]]

export function BotsPage() {
  const { t } = useI18n()
  const [creating, setCreating] = useState<Choice | null>(null)
  const [editing, setEditing] = useState<Chatbot | null>(null)
  const [job, setJob] = useState<Job | null>(null)
  // Pairing happens in Telegram, so the page has to ask until it is done.
  const q = useQuery({ queryKey: ['bots'], queryFn: () => api.get<Chatbot[]>('/bots'), refetchInterval: 4000 })
  const keepers = useQuery({ queryKey: ['keepers'], queryFn: () => api.get<Keeper[]>('/keepers'), refetchInterval: 4000 })
  const sample = (kind: Kind): BotSettings => ({
    enabled: true,
    welcome: t(kind === 'mailbox' ? 'bot_sample_mailbox' : 'bot_sample_welcome'),
    answers: kind === 'mailbox' ? [] : (['bot_sample_1', 'bot_sample_2', 'bot_sample_3'] as const).map((k) => ({ trigger: t(k), text: '' })),
    mailbox: kind !== 'faq',
  })
  return (
    <>
      <PageHeader title={t('nav_bots')} help={t('bots_help')} />
      <Loaded query={q}>
        {(bots) => (
          <section className="mb-8 space-y-4 empty:hidden">
            {bots.length + (keepers.data?.length ?? 0) > 0 && (
              <div className="grid gap-4 lg:grid-cols-2">
                {keepers.data?.map((k) => <KeeperCard key={k.id} keeper={k} />)}
                {bots.map((b) => <BotCard key={b.id} bot={b} onEdit={() => setEditing(b)} />)}
              </div>
            )}
            <ProjectGrid botsOnly empty={null} />
          </section>
        )}
      </Loaded>
      <h2 className="mb-3 font-medium">{t('bots_new')}</h2>
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
        {kinds.map(([kind, Icon]) => (
          <Card key={kind} className="flex flex-col p-4">
            <div className="flex items-center gap-3">
              <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-raised"><Icon className="size-5 text-brand-ink" /></span>
              <h3 className="font-semibold">{t(`bot_${kind}`)}</h3>
            </div>
            <p className="mt-3 text-muted">{t(`bot_${kind}_help` as MessageKey)}</p>
            <div className="mt-auto flex justify-end pt-4"><Button icon={Plus} aria-label={`${t('bot_create')}: ${t(`bot_${kind}`)}`} onClick={() => setCreating(kind)}>{t('bot_create')}</Button></div>
          </Card>
        ))}
      </div>
      {creating === 'code' && <AddDialog bot onClose={() => setCreating(null)} onStarted={(j) => { setCreating(null); setJob(j) }} />}
      {creating === 'keeper' && <KeeperDialog onClose={() => setCreating(null)} />}
      {creating && creating !== 'code' && creating !== 'keeper' && <BotDialog title={t(`bot_${creating}`)} settings={sample(creating)} onClose={() => setCreating(null)} />}
      {editing && <BotDialog title={`@${editing.username}`} id={editing.id} settings={editing} onClose={() => setEditing(null)} />}
      {job && <JobDialog key={job.id} job={job} onClose={() => setJob(null)} />}
    </>
  )
}

const settingsOf = ({ enabled, welcome, answers, mailbox }: BotSettings): BotSettings => ({ enabled, welcome, answers, mailbox })

function BotFather() {
  const { t } = useI18n()
  return <a className="inline-flex h-9 items-center gap-2 rounded-lg border px-3 font-medium" href="https://t.me/BotFather" target="_blank" rel="noreferrer"><ExternalLink className="size-4" />{t('tg_open_botfather')}</a>
}

function KeeperCard({ keeper }: { keeper: Keeper }) {
  const { t } = useI18n()
  const confirm = useConfirm()
  const remove = useAction(() => api.delete(`/keepers/${keeper.id}`), { refresh: [['keepers']], success: t('done') })
  const ask = async () => {
    if (await confirm({ title: t('bot_remove_title', { name: keeper.username }), body: t('bot_keeper_remove'), action: t('uninstall'), danger: true })) remove.mutate()
  }
  const facts = [keeper.container, keeper.people.length > 0 && t('bot_keeper_people', { names: keeper.people.join(', ') }), keeper.auto && t('bot_keeper_auto')].filter(Boolean)
  return (
    <Card className="flex flex-col p-4">
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <h3 className="truncate font-semibold">@{keeper.username}</h3>
          <Status tone={keeper.error ? 'bad' : 'good'}>{t(keeper.error ? 'service_failed' : 'running')}</Status>
        </div>
        <a href={keeper.link ?? `https://t.me/${keeper.username}`} target="_blank" rel="noreferrer" className="inline-flex h-9 items-center gap-1.5 rounded-lg border px-3 font-medium">{t('open')}<ExternalLink className="size-3.5" /></a>
      </div>
      <p className="mt-2 text-xs break-words text-muted">{facts.join(' · ')}</p>
      {(keeper.error || keeper.link) && (
        <div className="mt-3">
          {keeper.error ? <Notice tone="bad">{t(keeper.error === 'bad_token' ? 'bot_keeper_revoked' : `tg_error_${keeper.error}`)}</Notice> : <Notice>{t('bot_keeper_pair')}</Notice>}
        </div>
      )}
      <div className="mt-auto -mb-1.5 -ml-2 flex pt-3">
        <IconButton label={`${t('uninstall')}: ${keeper.username}`} icon={Trash2} busy={remove.isPending} onClick={() => void ask()} />
      </div>
    </Card>
  )
}

function KeeperDialog({ onClose }: { onClose: () => void }) {
  const { t, lang } = useI18n()
  const [token, setToken] = useState('')
  const [container, setContainer] = useState('')
  const q = useQuery({ queryKey: ['containers'], queryFn: () => api.get<Container[]>('/docker/containers') })
  const save = useAction(() => api.post('/keepers', { token, container, lang }), { refresh: [['keepers']], success: t('saved'), onSuccess: onClose })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate()
  }
  return (
    <Dialog
      title={t('bot_keeper')}
      onClose={onClose}
      footer={<><Button onClick={onClose}>{t('cancel')}</Button><Button variant="primary" type="submit" form="keeper" busy={save.isPending}>{t('bot_create')}</Button></>}
    >
      <form id="keeper" onSubmit={submit} className="space-y-5">
        <div className="space-y-3">
          <Field label={t('tg_token')} hint={t('bot_token_hint')} type="password" autoComplete="off" required value={token} onChange={(e) => setToken(e.target.value)} />
          <BotFather />
        </div>
        <Loaded query={q}>
          {(list) => (
            <label className="block">
              <span className="font-medium">{t('bot_keeper_container')}</span>
              <select required value={container} onChange={(e) => setContainer(e.target.value)} className="mt-1.5 h-9 w-full rounded-lg border bg-surface px-3">
                <option value="" disabled>{t('bot_keeper_choose')}</option>
                {[...list].sort((a, b) => a.name.localeCompare(b.name)).map((c) => <option key={c.id}>{c.name}</option>)}
              </select>
              <span className="mt-1 block text-xs text-muted">{t('bot_keeper_container_hint')}</span>
            </label>
          )}
        </Loaded>
      </form>
    </Dialog>
  )
}

function BotCard({ bot, onEdit }: { bot: Chatbot; onEdit: () => void }) {
  const { t } = useI18n()
  const confirm = useConfirm()
  const refresh = [['bots']]
  const toggle = useAction(() => api.put(`/bots/${bot.id}`, { ...settingsOf(bot), enabled: !bot.enabled }), { refresh })
  const remove = useAction(() => api.delete(`/bots/${bot.id}`), { refresh, success: t('done') })
  const ask = async () => {
    if (await confirm({ title: t('bot_remove_title', { name: bot.username }), body: t('bot_remove_body'), action: t('uninstall'), danger: true })) remove.mutate()
  }
  const waiting = bot.enabled && bot.mailbox && !bot.paired
  const facts = [bot.answers.length > 0 && t('bot_answer_count', { n: bot.answers.length }), bot.mailbox && bot.paired && t('bot_mailbox_state')].filter(Boolean)
  return (
    <Card className="flex flex-col p-4">
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <h3 className="truncate font-semibold">@{bot.username}</h3>
          <Status tone={!bot.enabled ? 'neutral' : bot.error ? 'bad' : 'good'}>{t(!bot.enabled ? 'bot_off' : bot.error ? 'service_failed' : 'running')}</Status>
        </div>
        <a href={waiting && bot.link ? bot.link : `https://t.me/${bot.username}`} target="_blank" rel="noreferrer" className="inline-flex h-9 items-center gap-1.5 rounded-lg border px-3 font-medium">{t('open')}<ExternalLink className="size-3.5" /></a>
      </div>
      {facts.length > 0 && <p className="mt-2 text-xs text-muted">{facts.join(' · ')}</p>}
      {(bot.error || waiting) && (
        <div className="mt-3 space-y-2">
          {bot.error && <Notice tone="bad">{t(bot.error === 'bad_token' ? 'bot_token_revoked' : `tg_error_${bot.error}`)}</Notice>}
          {waiting && !bot.error && <Notice>{t('bot_pair')}</Notice>}
        </div>
      )}
      <div className="mt-auto -mb-1.5 -ml-2 flex pt-3">
        <IconButton label={`${t(bot.enabled ? 'stop' : 'start')}: ${bot.username}`} icon={Power} busy={toggle.isPending} onClick={() => toggle.mutate()} />
        <IconButton label={`${t('bot_edit')}: ${bot.username}`} icon={Pencil} onClick={onEdit} />
        <IconButton label={`${t('uninstall')}: ${bot.username}`} icon={Trash2} busy={remove.isPending} onClick={() => void ask()} />
      </div>
    </Card>
  )
}

function BotDialog({ title, id, settings, onClose }: { title: string; id?: string; settings: BotSettings; onClose: () => void }) {
  const { t, lang } = useI18n()
  const [token, setToken] = useState('')
  const [form, setForm] = useState(() => ({ ...settingsOf(settings), answers: settings.answers.map((a, key) => ({ ...a, key })) }))
  const [next, setNext] = useState(settings.answers.length)
  const change = (key: number, part: Partial<{ trigger: string; text: string }>) => setForm({ ...form, answers: form.answers.map((a) => (a.key === key ? { ...a, ...part } : a)) })
  const save = useAction(
    () => {
      const body = { ...form, answers: form.answers.map(({ trigger, text }) => ({ trigger, text })), token, lang }
      return id ? api.put(`/bots/${id}`, body) : api.post('/bots', body)
    },
    { refresh: [['bots']], success: t('saved'), onSuccess: onClose },
  )
  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate()
  }
  const tokenField = <Field label={t(id ? 'bot_token_new' : 'tg_token')} hint={t(id ? 'bot_token_new_hint' : 'bot_token_hint')} type="password" autoComplete="off" required={!id} value={token} onChange={(e) => setToken(e.target.value)} />
  return (
    <Dialog
      title={title}
      onClose={onClose}
      footer={<><Button onClick={onClose}>{t('cancel')}</Button><Button variant="primary" type="submit" form="bot" busy={save.isPending}>{t(id ? 'save' : 'bot_create')}</Button></>}
    >
      <form id="bot" onSubmit={submit} className="space-y-5">
        {!id && (
          <div className="space-y-3">
            {tokenField}
            <BotFather />
          </div>
        )}
        <TextArea label={t('bot_welcome')} hint={t('bot_welcome_hint')} rows={3} required maxLength={3500} value={form.welcome} onChange={(welcome) => setForm({ ...form, welcome })} />
        <fieldset>
          <legend className="font-medium">{t('bot_answers')}</legend>
          <p className="mt-1 mb-3 text-xs text-muted">{t('bot_answers_help')}</p>
          <div className="space-y-3">
            {form.answers.map((a) => (
              <div key={a.key} className="space-y-2 rounded-xl border p-3">
                <div className="flex gap-1">
                  <Input aria-label={t('bot_trigger')} placeholder={t('bot_trigger')} required maxLength={40} value={a.trigger} onChange={(e) => change(a.key, { trigger: e.target.value })} />
                  <IconButton label={`${t('delete')}: ${a.trigger}`} icon={X} onClick={() => setForm({ ...form, answers: form.answers.filter((x) => x.key !== a.key) })} />
                </div>
                <textarea aria-label={`${t('bot_text')}: ${a.trigger}`} rows={2} required maxLength={3500} placeholder={t('bot_sample_text')} value={a.text} onChange={(e) => change(a.key, { text: e.target.value })} className="w-full rounded-lg border bg-surface px-3 py-2 placeholder:text-muted" />
              </div>
            ))}
            <Button icon={Plus} disabled={form.answers.length >= 50} onClick={() => { setForm({ ...form, answers: [...form.answers, { trigger: '', text: '', key: next }] }); setNext(next + 1) }}>{t('bot_answer_add')}</Button>
          </div>
        </fieldset>
        <label className="flex items-center gap-2.5 font-medium"><input type="checkbox" checked={form.mailbox} onChange={(e) => setForm({ ...form, mailbox: e.target.checked })} />{t('bot_mailbox_on')}</label>
        {id && tokenField}
      </form>
    </Dialog>
  )
}

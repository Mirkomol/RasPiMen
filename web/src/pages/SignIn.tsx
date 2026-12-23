import { type FormEvent, useState } from 'react'
import { Brand } from '../components/Layout'
import { Button, Field } from '../components/ui'
import { api } from '../lib/api'
import { useAction } from '../lib/hooks'
import { useI18n } from '../lib/i18n'

export function SignInPage({ setup }: { setup: boolean }) {
  const { t, lang, setLang, errorText } = useI18n()
  const [code, setCode] = useState('')
  const [password, setPassword] = useState('')
  const [repeat, setRepeat] = useState('')
  const [mismatch, setMismatch] = useState(false)
  const submit = useAction(() => api.post(setup ? '/auth/setup' : '/auth/login', { code, password }), { refresh: [['auth']], quiet: true })
  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    const bad = setup && password !== repeat
    setMismatch(bad)
    if (!bad) submit.mutate()
  }
  const error = mismatch ? t('password_mismatch') : submit.error ? errorText(submit.error) : ''
  return (
    <div className="grid min-h-dvh place-items-center p-4">
      <div className="w-full max-w-sm">
        <div className="mb-8 flex items-center justify-between">
          <Brand />
          <Button variant="ghost" onClick={() => setLang(lang === 'uz' ? 'en' : 'uz')}>
            {lang === 'uz' ? 'English' : 'Özbekcha'}
          </Button>
        </div>
        <h1 className="text-2xl font-semibold tracking-tight">{t(setup ? 'setup_title' : 'login_title')}</h1>
        {setup && (
          <div className="mt-3 text-muted">
            <p>{t('setup_help')}</p>
            <code className="mt-2 block rounded-lg border bg-surface px-3 py-2 font-mono text-ink select-all">sudo raspimen setup-code</code>
          </div>
        )}
        <form onSubmit={onSubmit} className="mt-6 space-y-4">
          {setup && <Field label={t('setup_code')} value={code} onChange={(e) => setCode(e.target.value)} placeholder="XXXX-XXXX-XXXX" autoComplete="one-time-code" required autoFocus className="font-mono uppercase" />}
          <Field label={t('password')} type="password" value={password} onChange={(e) => setPassword(e.target.value)} hint={setup ? t('password_hint') : undefined} minLength={setup ? 10 : undefined} autoComplete={setup ? 'new-password' : 'current-password'} required autoFocus={!setup} />
          {setup && <Field label={t('password_repeat')} type="password" value={repeat} onChange={(e) => setRepeat(e.target.value)} autoComplete="new-password" required />}
          {error && <p role="alert" className="text-bad">{error}</p>}
          <Button type="submit" variant="primary" busy={submit.isPending} className="w-full">
            {t(setup ? 'setup_submit' : 'login_submit')}
          </Button>
        </form>
      </div>
    </div>
  )
}

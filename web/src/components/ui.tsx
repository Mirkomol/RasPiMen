import type { UseQueryResult } from '@tanstack/react-query'
import { CircleAlert, CircleCheck, LoaderCircle, type LucideIcon, X } from 'lucide-react'
import {
  type ButtonHTMLAttributes, type ComponentProps, createContext, type ReactNode, use, useCallback, useEffect, useId, useRef, useState,
} from 'react'
import { useI18n } from '../lib/i18n'

const cx = (...c: (string | false | undefined)[]) => c.filter(Boolean).join(' ')

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger'

const variants: Record<Variant, string> = {
  primary: 'bg-brand text-white hover:brightness-110',
  secondary: 'border bg-surface hover:bg-raised',
  ghost: 'text-muted hover:bg-raised hover:text-ink',
  danger: 'bg-[#c42b2c] text-white hover:brightness-110',
}

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: Variant
  icon?: LucideIcon
  busy?: boolean
}

export function Button({ variant = 'secondary', icon: Icon, busy, children, className, disabled, ...rest }: ButtonProps) {
  return (
    <button
      type="button"
      disabled={disabled || busy}
      className={cx(
        'inline-flex h-9 shrink-0 items-center justify-center gap-2 rounded-lg px-3 font-medium whitespace-nowrap transition disabled:opacity-50',
        variants[variant],
        className,
      )}
      {...rest}
    >
      {busy ? <LoaderCircle className="size-4 animate-spin" /> : Icon && <Icon className="size-4" />}
      {children}
    </button>
  )
}

/** An icon-only button. The label is read by screen readers and shown on hover. */
export function IconButton({ label, icon: Icon, busy, className, ...rest }: Omit<ButtonProps, 'variant'> & { label: string; icon: LucideIcon }) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      {...rest}
      disabled={rest.disabled || busy}
      className={cx('inline-grid size-9 shrink-0 place-items-center rounded-lg text-muted transition hover:bg-raised hover:text-ink disabled:opacity-40', className)}
    >
      {busy ? <LoaderCircle className="size-4 animate-spin" /> : <Icon className="size-4" />}
    </button>
  )
}

export function Card({ className, ...rest }: ComponentProps<'section'>) {
  return <section className={cx('min-w-0 rounded-xl border bg-surface', className)} {...rest} />
}

export function CardTitle({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex min-h-14 items-center justify-between gap-3 px-4">
      <h2 className="font-medium">{children}</h2>
      {action}
    </div>
  )
}

export function PageHeader({ title, help, children }: { title: string; help?: ReactNode; children?: ReactNode }) {
  return (
    <header className="mb-5 flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 className="text-xl font-semibold tracking-tight">{title}</h1>
        {help && <p className="mt-1 max-w-2xl text-muted">{help}</p>}
      </div>
      {children && <div className="flex flex-wrap items-center gap-2">{children}</div>}
    </header>
  )
}

export type Tone = 'good' | 'warn' | 'bad' | 'neutral'

const tones: Record<Tone, [string, string]> = {
  good: ['text-good', 'bg-good'],
  warn: ['text-warn', 'bg-warn'],
  bad: ['text-bad', 'bg-bad'],
  neutral: ['text-muted', 'bg-muted'],
}

export function Status({ tone, children }: { tone: Tone; children: ReactNode }) {
  return (
    <span className={cx('inline-flex items-center gap-1.5 whitespace-nowrap', tones[tone][0])}>
      <span className={cx('size-1.5 rounded-full', tones[tone][1])} />
      {children}
    </span>
  )
}

export function Notice({ tone = 'warn', children }: { tone?: Tone; children: ReactNode }) {
  return (
    <div className="flex items-start gap-2.5 rounded-xl border bg-surface px-4 py-3">
      <CircleAlert className={cx('mt-0.5 size-4 shrink-0', tones[tone][0])} />
      <div className="min-w-0">{children}</div>
    </div>
  )
}

const field = 'h-9 w-full min-w-0 rounded-lg border bg-surface px-3 placeholder:text-muted'

export function Input({ className, ...rest }: ComponentProps<'input'>) {
  return <input className={cx(field, className)} autoCapitalize="off" autoCorrect="off" spellCheck={false} {...rest} />
}

export function Field({ label, hint, ...rest }: ComponentProps<'input'> & { label: string; hint?: string }) {
  const id = useId()
  return (
    <div>
      <label htmlFor={id} className="mb-1.5 block font-medium">
        {label}
      </label>
      <Input id={id} aria-describedby={hint && `${id}-hint`} {...rest} />
      {hint && (
        <p id={`${id}-hint`} className="mt-1.5 text-xs text-muted">
          {hint}
        </p>
      )}
    </div>
  )
}

export function TextArea({ label, hint, value, onChange, rows, placeholder, required, code, maxLength }: { label: string; hint?: string; value: string; onChange: (v: string) => void; rows: number; placeholder?: string; required?: boolean; code?: boolean; maxLength?: number }) {
  const id = useId()
  return (
    <div>
      <label htmlFor={id} className="mb-1.5 block font-medium">{label}</label>
      <textarea id={id} aria-describedby={hint && `${id}-hint`} rows={rows} maxLength={maxLength} required={required} placeholder={placeholder} spellCheck={false} autoCapitalize="off" autoCorrect="off" value={value} onChange={(e) => onChange(e.target.value)} className={cx('w-full rounded-lg border bg-surface px-3 py-2 placeholder:text-muted', code && 'font-mono text-xs')} />
      {hint && <p id={`${id}-hint`} className="mt-1.5 text-xs text-muted">{hint}</p>}
    </div>
  )
}

export function Segmented<T extends string>({ value, options, onChange, label }: {
  value: T
  options: { value: T; label: string }[]
  onChange: (v: T) => void
  label: string
}) {
  return (
    <div role="radiogroup" aria-label={label} className="inline-flex max-w-full overflow-x-auto rounded-lg border bg-raised p-0.5">
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={o.value === value}
          onClick={() => onChange(o.value)}
          className={cx(
            'h-8 rounded-md px-3 font-medium whitespace-nowrap transition',
            o.value === value ? 'bg-surface text-ink shadow-xs' : 'text-muted hover:text-ink',
          )}
        >
          {o.label}
        </button>
      ))}
    </div>
  )
}

export function Meter({ value, label }: { value: number; label: string }) {
  const color = value >= 90 ? 'bg-bad' : value >= 75 ? 'bg-warn' : 'bg-series-1'
  const shown = Math.min(100, Math.max(0, value))
  return (
    <div role="meter" aria-label={label} aria-valuenow={Math.round(shown)} aria-valuemin={0} aria-valuemax={100} className="h-1.5 overflow-hidden rounded-full bg-raised">
      <div className={cx('h-full rounded-full transition-[width] duration-500', color)} style={{ width: `${shown}%` }} />
    </div>
  )
}

export function Dialog({ title, onClose, children, footer, wide }: {
  title: ReactNode
  onClose: () => void
  children?: ReactNode
  footer?: ReactNode
  wide?: boolean
}) {
  const ref = useRef<HTMLDialogElement>(null)
  const { t } = useI18n()
  const id = useId()
  useEffect(() => {
    const d = ref.current
    d?.showModal()
    return () => d?.close()
  }, [])
  return (
    <dialog
      ref={ref}
      aria-labelledby={id}
      onCancel={(e) => {
        e.preventDefault()
        onClose()
      }}
      className={cx('m-auto max-h-[92dvh] w-[calc(100%-2rem)] flex-col rounded-2xl border bg-surface text-ink shadow-2xl open:flex', wide ? 'max-w-4xl' : 'max-w-md')}
    >
      <div className="flex items-center justify-between gap-3 py-3 pr-3 pl-5">
        <h2 id={id} className="min-w-0 truncate text-base font-semibold">
          {title}
        </h2>
        <IconButton label={t('close')} icon={X} onClick={onClose} />
      </div>
      <div className="min-h-0 flex-1 overflow-auto px-5 pb-5">{children}</div>
      {footer && <div className="flex flex-wrap justify-end gap-2 border-t px-5 py-3">{footer}</div>}
    </dialog>
  )
}

interface ConfirmRequest {
  title: string
  body?: ReactNode
  action: string
  danger?: boolean
}

type Toast = { id: number; text: string; kind: 'ok' | 'error' }

const FeedbackContext = createContext<{
  toast: (text: string, kind?: Toast['kind']) => void
  confirm: (r: ConfirmRequest) => Promise<boolean>
} | null>(null)

export function FeedbackProvider({ children }: { children: ReactNode }) {
  const { t } = useI18n()
  const [toasts, setToasts] = useState<Toast[]>([])
  const [ask, setAsk] = useState<(ConfirmRequest & { resolve: (ok: boolean) => void }) | null>(null)
  const next = useRef(0)
  const toast = useCallback((text: string, kind: Toast['kind'] = 'ok') => {
    const id = next.current++
    setToasts((l) => [...l.slice(-3), { id, text, kind }])
    window.setTimeout(() => setToasts((l) => l.filter((x) => x.id !== id)), kind === 'error' ? 8000 : 3500)
  }, [])
  const confirm = useCallback((r: ConfirmRequest) => new Promise<boolean>((resolve) => setAsk({ ...r, resolve })), [])
  const answer = (ok: boolean) => {
    ask?.resolve(ok)
    setAsk(null)
  }
  return (
    <FeedbackContext value={{ toast, confirm }}>
      {children}
      {ask && (
        <Dialog
          title={ask.title}
          onClose={() => answer(false)}
          footer={
            <>
              <Button onClick={() => answer(false)}>{t('cancel')}</Button>
              <Button variant={ask.danger ? 'danger' : 'primary'} onClick={() => answer(true)}>
                {ask.action}
              </Button>
            </>
          }
        >
          <div className="text-muted">{ask.body}</div>
        </Dialog>
      )}
      <ToastList toasts={toasts} />
    </FeedbackContext>
  )
}

/** A popover sits in the top layer, so messages stay visible above dialogs. */
function ToastList({ toasts }: { toasts: Toast[] }) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const el = ref.current
    if (!el) return
    if (el.matches(':popover-open')) el.hidePopover()
    if (toasts.length > 0) el.showPopover()
  }, [toasts])
  return (
    <div ref={ref} popover="manual" role="status" className="fixed inset-auto right-4 bottom-4 m-0 w-80 max-w-[calc(100vw-2rem)] space-y-2 bg-transparent p-0 text-ink">
      {toasts.map((x) => (
        <div key={x.id} className="flex items-start gap-2.5 rounded-xl border bg-surface px-4 py-3 shadow-lg">
          {x.kind === 'ok' ? <CircleCheck className="mt-0.5 size-4 shrink-0 text-good" /> : <CircleAlert className="mt-0.5 size-4 shrink-0 text-bad" />}
          <span className="min-w-0 break-words">{x.text}</span>
        </div>
      ))}
    </div>
  )
}

function useFeedback() {
  const ctx = use(FeedbackContext)
  if (!ctx) throw new Error('FeedbackProvider is missing')
  return ctx
}
export const useToast = () => useFeedback().toast
export const useConfirm = () => useFeedback().confirm

export function Empty({ icon: Icon, title, children }: { icon: LucideIcon; title: string; children?: ReactNode }) {
  return (
    <div className="flex flex-col items-center gap-2 px-6 py-14 text-center">
      <Icon className="size-6 text-muted" />
      <p className="font-medium">{title}</p>
      {children && <div className="max-w-sm text-muted">{children}</div>}
    </div>
  )
}

/** Renders the loading and error states of a query, then its data. */
export function Loaded<T>({ query, children }: { query: UseQueryResult<T>; children: (data: T) => ReactNode }) {
  const { t, errorText } = useI18n()
  if (query.data !== undefined) return children(query.data)
  if (query.error) {
    return (
      <Empty icon={CircleAlert} title={t('load_failed')}>
        <p className="mb-4 break-words">{errorText(query.error)}</p>
        <Button onClick={() => void query.refetch()}>{t('retry')}</Button>
      </Empty>
    )
  }
  return (
    <div className="grid place-items-center py-16 text-muted" role="status" aria-label={t('loading')}>
      <LoaderCircle className="size-5 animate-spin" />
    </div>
  )
}

export function Table({ head, children }: { head: ReactNode; children: ReactNode }) {
  return (
    <div className="relative overflow-x-auto">
      <table className="w-full text-left [&_td]:px-2 [&_td]:py-2 sm:[&_td]:px-4 [&_th]:px-2 [&_th]:py-2.5 sm:[&_th]:px-4 [&_th]:font-medium [&_th]:whitespace-nowrap [&_th]:text-muted">
        <thead className="border-b">
          <tr>{head}</tr>
        </thead>
        <tbody className="[&>tr]:border-b [&>tr]:last:border-0 [&>tr]:hover:bg-raised/50">{children}</tbody>
      </table>
    </div>
  )
}

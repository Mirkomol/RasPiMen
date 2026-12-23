import { createContext, type ReactNode, use, useCallback, useEffect, useMemo, useState } from 'react'
import { ApiError } from './api'
import { type MessageKey, messages } from './messages'

export type Lang = 'uz' | 'en'
type Params = Record<string, string | number>

export function translate(lang: Lang, key: MessageKey, params: Params = {}): string {
  return messages[key][lang === 'uz' ? 0 : 1].replace(/\{(\w+)\}/g, (all, name: string) => String(params[name] ?? all))
}

const Context = createContext<{ lang: Lang; setLang: (l: Lang) => void } | null>(null)

function initial(): Lang {
  const saved = localStorage.getItem('lang')
  if (saved === 'uz' || saved === 'en') return saved
  return navigator.language.startsWith('en') ? 'en' : 'uz'
}

export function I18nProvider({ children }: { children: ReactNode }) {
  const [lang, setLang] = useState(initial)
  useEffect(() => {
    localStorage.setItem('lang', lang)
    document.documentElement.lang = lang
  }, [lang])
  const value = useMemo(() => ({ lang, setLang }), [lang])
  return <Context value={value}>{children}</Context>
}

export function useI18n() {
  const ctx = use(Context)
  if (!ctx) throw new Error('I18nProvider is missing')
  const { lang, setLang } = ctx
  const t = useCallback((key: MessageKey, params?: Params) => translate(lang, key, params), [lang])
  const errorText = useCallback((e: unknown) => describeError(lang, e), [lang])
  return { lang, setLang, t, errorText }
}

/** Shows a translated text for known codes and the original message otherwise. */
export function describeError(lang: Lang, e: unknown): string {
  if (e instanceof ApiError) {
    const key = `err_${e.code}`
    if (key in messages) {
      return translate(lang, key as MessageKey, { detail: e.message.slice(e.message.lastIndexOf(':') + 1).trim() })
    }
    return e.message
  }
  return e instanceof Error ? e.message : String(e)
}

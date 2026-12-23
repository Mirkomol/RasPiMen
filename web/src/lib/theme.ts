import { useSyncExternalStore } from 'react'

export type Theme = 'system' | 'light' | 'dark'

const media = matchMedia('(prefers-color-scheme: dark)')
const listeners = new Set<() => void>()

function read(): Theme {
  const v = localStorage.getItem('theme')
  return v === 'light' || v === 'dark' ? v : 'system'
}

function apply() {
  const theme = read()
  const dark = theme === 'dark' || (theme === 'system' && media.matches)
  document.documentElement.dataset.theme = dark ? 'dark' : 'light'
  document.querySelector('meta[name=theme-color]')?.setAttribute('content', dark ? '#111113' : '#fafafa')
  for (const l of listeners) l()
}

media.addEventListener('change', apply)
apply()

export function setTheme(theme: Theme) {
  localStorage.setItem('theme', theme)
  apply()
}

export function useTheme(): Theme {
  return useSyncExternalStore((l) => {
    listeners.add(l)
    return () => listeners.delete(l)
  }, read)
}

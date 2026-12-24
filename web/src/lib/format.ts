import type { Lang } from './i18n'

export function bytes(n: number, digits = 1): string {
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  while (n >= 1000 && i < units.length - 1) {
    n /= 1024
    i++
  }
  return `${n.toFixed(i === 0 || n >= 100 ? 0 : digits)} ${units[i]}`
}

export const rate = (n: number) => `${bytes(n)}/s`

export const percent = (n: number) => `${n < 10 ? n.toFixed(1) : Math.round(n)}%`

export function duration(seconds: number, lang: Lang): string {
  const [d, h, m] = lang === 'uz' ? ['kun', 'soat', 'daq'] : ['d', 'h', 'min']
  const days = Math.floor(seconds / 86400)
  const hours = Math.floor((seconds % 86400) / 3600)
  const minutes = Math.floor((seconds % 3600) / 60)
  if (days > 0) return `${days} ${d} ${hours} ${h}`
  if (hours > 0) return `${hours} ${h} ${minutes} ${m}`
  return `${minutes} ${m}`
}

const pad = (n: number) => String(n).padStart(2, '0')

export function dateTime(ms: number): string {
  const d = new Date(ms)
  return `${pad(d.getDate())}.${pad(d.getMonth() + 1)}.${d.getFullYear()} ${clock(ms)}`
}

export function clock(ms: number, seconds = false): string {
  const d = new Date(ms)
  return `${pad(d.getHours())}:${pad(d.getMinutes())}${seconds ? `:${pad(d.getSeconds())}` : ''}`
}

/** Rounds up to 1, 2 or 5 times a power of two-based unit, for axis limits. */
export function niceMax(n: number): number {
  const unit = 1024 ** Math.max(0, Math.floor(Math.log(Math.max(n, 1)) / Math.log(1024)))
  const v = n / unit
  const step = [1, 2, 5, 10, 20, 50, 100, 200, 500, 1000].find((s) => v <= s) ?? 1024
  return step * unit
}

export function joinPath(dir: string, name: string): string {
  return dir === '/' ? `/${name}` : `${dir}/${name}`
}

export function parentPath(path: string): string {
  return path.slice(0, path.lastIndexOf('/')) || '/'
}

/** Suggests a project name from a repository address or a folder. */
export const projectName = (source: string) =>
  (source.trim().replace(/\/+$/, '').split('/').pop() ?? '')
    .replace(/\.git$/, '')
    .toLowerCase()
    .replace(/[^a-z0-9_-]+/g, '-')
    .replace(/^[-_]+|-+$/g, '')
    .slice(0, 40)

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
  ) {
    super(message)
  }
}

/** Fired when the session has ended, so the app can show the sign-in page. */
export const signedOut = new EventTarget()

export function toError(status: number, body: string): ApiError {
  if (status === 401) signedOut.dispatchEvent(new Event('signedout'))
  try {
    const { error } = JSON.parse(body) as { error: { code: string; message: string } }
    return new ApiError(status, error.code, error.message)
  } catch {
    return new ApiError(status, 'http', body.trim() || `HTTP ${status}`)
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(`/api${path}`, {
      method,
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, 'offline', 'network error')
  }
  if (!res.ok) throw toError(res.status, await res.text())
  return (await res.json()) as T
}

export const api = {
  get: <T,>(path: string) => request<T>('GET', path),
  post: <T = unknown,>(path: string, body: unknown = {}) => request<T>('POST', path, body),
  put: <T = unknown,>(path: string, body: unknown) => request<T>('PUT', path, body),
  delete: <T = unknown,>(path: string) => request<T>('DELETE', path),
}

/** Uploads one file. XMLHttpRequest is used because fetch has no upload progress. */
export function upload(dir: string, file: File, overwrite: boolean, onProgress: (share: number) => void): Promise<void> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    const query = new URLSearchParams({ dir, name: file.name, overwrite: overwrite ? '1' : '0' })
    xhr.open('PUT', `/api/files/upload?${query}`)
    xhr.upload.onprogress = (e) => e.lengthComputable && onProgress(e.loaded / e.total)
    xhr.onload = () => (xhr.status < 300 ? resolve() : reject(toError(xhr.status, xhr.responseText)))
    xhr.onerror = () => reject(new ApiError(0, 'offline', 'network error'))
    xhr.send(file)
  })
}

export interface AuthStatus { setupRequired: boolean; authenticated: boolean; version?: string }

export interface Sample {
  t: number
  cpu: number
  cores?: number[]
  memUsed: number
  memTotal: number
  swapUsed: number
  swapTotal: number
  temp: number | null
  fanRpm: number | null
  load1: number
  netRx: number
  netTx: number
  diskRead: number
  diskWrite: number
}

export interface SystemInfo {
  model: string
  hostname: string
  os: string
  kernel: string
  arch: string
  cores: number
  uptimeSeconds: number
  disks: { device: string; mount: string; fsType: string; total: number; used: number; free: number }[]
  throttle: { underVoltage: boolean; throttled: boolean; underVoltagePast: boolean; throttledPast: boolean } | null
  rebootRequired: boolean
}

export interface Process {
  pid: number
  name: string
  command: string
  user: string
  state: string
  cpu: number
  memory: number
  threads: number
  start: number
}

export interface Service {
  unit: string
  description: string
  active: string
  sub: string
  startup: string
  critical: boolean
}

export interface Container {
  id: string
  name: string
  image: string
  state: string
  status: string
  project: string
  created: number
  ports: { public: number; private: number; type: string }[]
  cpu: number
  memory: number
}

export interface DockerImage { id: string; tags: string[]; size: number; created: number; inUse: boolean }

type Localized = { uz: string; en: string }

export interface StoreApp {
  id: string
  name: string
  icon: string
  category: string
  description: Localized
  website: string
  webScheme?: string
  webPath?: string
  minMemoryMB: number
  notes?: Localized
  fields: { key: string; type: 'port' | 'text' | 'password'; label: Localized; default?: string; generate?: boolean; hidden?: boolean }[]
  installed: boolean
  state: '' | 'running' | 'partial' | 'stopped'
  port: string
}

export interface Project {
  name: string
  source: 'git' | 'folder' | 'compose' | 'found'
  url?: string
  bot?: string
  dir: string
  env?: string
  managed: boolean
  updatable: boolean
  state: 'running' | 'partial' | 'stopped'
  containers: { id: string; name: string; state: string }[]
  ports: number[]
}

export interface FileEntry { name: string; dir: boolean; link?: string; size: number; mode: string; modified: number }

export interface Pin {
  gpio: number
  mode: 'input' | 'output' | 'none' | 'alt'
  level: 'high' | 'low' | ''
  pull: 'up' | 'down' | 'none'
  function: string
}

export interface NetworkInfo {
  port: string
  status: {
    hostname: string
    interfaces: { name: string; mac: string; up: boolean; physical: boolean; wifi: boolean; ips: string[] }[]
    tailscale: { installed: boolean; state: string; dnsName: string; ips: string[]; https: boolean }
  }
}

export interface Telegram { connected: boolean; paired: boolean; username: string; report: string; link?: string; error?: 'conflict' | 'bad_token' | 'offline' }

export interface BotSettings { enabled: boolean; welcome: string; answers: { trigger: string; text: string }[]; mailbox: boolean }

export interface Keeper { id: string; username: string; container: string; auto: boolean; people: string[]; link?: string; error?: 'conflict' | 'bad_token' | 'offline' }
export interface Chatbot extends BotSettings { id: string; username: string; paired: boolean; link?: string; error?: 'conflict' | 'bad_token' | 'offline' }

export interface Wifi { ssid: string; signal: number; security: string; active: boolean }

export interface Updates { checked: number; packages: { name: string; current: string; new: string; security: boolean }[] }

export interface Job { id: string; kind: string; title: string; status: 'running' | 'done' | 'failed'; error?: string }

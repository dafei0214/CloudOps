// Thin fetch wrapper: JSON in/out, bearer token, step-up (428) handling.
import { useAuth } from '../store'
import { fmtTime, fmtInZone } from './time'
export { fmtTime, fmtInZone }

export class ApiError extends Error {
  status: number
  constructor(status: number, msg: string) { super(msg); this.status = status }
}

type StepUpHandler = () => Promise<boolean>
let stepUpHandler: StepUpHandler | null = null
export function onStepUp(h: StepUpHandler) { stepUpHandler = h }
// requestStepUp shows the re-verification dialog (used by XHR uploads).
export async function requestStepUp() { return stepUpHandler ? stepUpHandler() : false }

export async function api<T = any>(method: string, url: string, body?: any, retry = true): Promise<T> {
  const auth = useAuth()
  const res = await fetch(url, {
    method,
    headers: { 'Content-Type': 'application/json', ...(auth.token ? { Authorization: 'Bearer ' + auth.token } : {}) },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (res.status === 401 && !url.endsWith('/api/login')) {
    auth.logout()
    location.hash = '#/login'
    throw new ApiError(401, '会话已过期，请重新登录')
  }
  // 428 = this action needs a fresh MFA/password re-verification
  if (res.status === 428 && retry && stepUpHandler) {
    if (await stepUpHandler()) return api(method, url, body, false)
    throw new ApiError(428, '已取消二次验证')
  }
  const text = await res.text()
  const data = text ? JSON.parse(text) : null
  if (!res.ok) throw new ApiError(res.status, data?.error || res.statusText)
  return data as T
}

export const get = <T = any>(u: string) => api<T>('GET', u)
export const post = <T = any>(u: string, b?: any) => api<T>('POST', u, b ?? {})
export const put = <T = any>(u: string, b?: any) => api<T>('PUT', u, b ?? {})
export const del = <T = any>(u: string) => api<T>('DELETE', u)

export function wsURL(path: string) {
  return (location.protocol === 'https:' ? 'wss://' : 'ws://') + location.host + path
}

export function fmtBytes(n: number, perSec = false) {
  if (!n && n !== 0) return '-'
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  while (n >= 1024 && i < u.length - 1) { n /= 1024; i++ }
  return (n >= 100 || i === 0 ? n.toFixed(0) : n.toFixed(1)) + ' ' + u[i] + (perSec ? '/s' : '')
}

export function fmtUptime(s: number) {
  if (!s) return '-'
  const d = Math.floor(s / 86400), h = Math.floor((s % 86400) / 3600), m = Math.floor((s % 3600) / 60)
  return d > 0 ? `${d}天${h}小时` : h > 0 ? `${h}小时${m}分` : `${m}分`
}


// verGte compares dotted versions: verGte('0.10.0', '0.3.0') === true
export function verGte(v: string | undefined, min: string) {
  const a = (v || '0').split(/[.-]/).map(x => parseInt(x) || 0), b = min.split('.').map(x => parseInt(x) || 0)
  for (let i = 0; i < 3; i++) if ((a[i] || 0) !== (b[i] || 0)) return (a[i] || 0) > (b[i] || 0)
  return true
}


export function fmtUnix(sec?: number) { return sec ? fmtTime(new Date(sec * 1000).toISOString()) : '-' }

// saveAuthed downloads a protected file (step-up aware) and saves it under filename.
export async function saveAuthed(method: string, url: string, filename: string, retry = true): Promise<void> {
  const res = await fetch(url, { method, headers: { Authorization: 'Bearer ' + useAuth().token } })
  if (res.status === 428 && retry && stepUpHandler) {
    if (await stepUpHandler()) return saveAuthed(method, url, filename, false)
    throw new ApiError(428, '已取消二次验证')
  }
  if (!res.ok) { let m = res.statusText; try { m = (await res.json()).error || m } catch {} throw new ApiError(res.status, m) }
  const a = document.createElement('a')
  a.href = URL.createObjectURL(await res.blob()); a.download = filename; a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 10000)
}

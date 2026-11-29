// One-click entry helpers. A window is opened synchronously (so popup
// blockers allow it) and then pointed at the session page / login URL.
import { post } from './http'

export function openSSH(serverId: number, credentialId?: number) {
  window.open(`#/terminal/${serverId}${credentialId ? '?cred=' + credentialId : ''}`, '_blank')
}
export function openRDP(serverId: number, credentialId?: number) {
  window.open(`#/rdp/${serverId}${credentialId ? '?cred=' + credentialId : ''}`, '_blank')
}
export function openDesktop(serverId: number) {
  window.open(`#/desktop/${serverId}`, '_blank')
}
export async function openApp(appId: number, onError: (m: string) => void) {
  const w = window.open('about:blank', '_blank')
  try {
    const r = await post<{ url: string; mode: string }>('/api/connect/app', { app_id: appId })
    if (w) w.location.href = r.url
    else location.href = r.url
    return r.mode
  } catch (e: any) {
    w?.close()
    onError(e.message)
  }
}

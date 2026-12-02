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

// Native RDP: the platform hands back a cloudops:// link that the Windows
// client (cloudops-client.exe) handles by opening mstsc through the platform.
export async function openNativeRDP(serverId: number, credentialId?: number) {
  const r = await post<{ url: string }>('/api/connect/rdp-native', { server_id: serverId, credential_id: credentialId || 0 })
  location.href = r.url
}
export const clientDownload = '/api/agent/download/cloudops-client-windows-amd64.exe'
export function clientInstalled() { try { return localStorage.getItem('co_client') === '1' } catch { return false } }
export function markClientInstalled() { try { localStorage.setItem('co_client', '1') } catch {} }

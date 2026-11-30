import { defineStore } from 'pinia'
import { fmtInZone } from './api/time'

export interface User { id: number; username: string; display_name: string; role: string; mfa_enabled: boolean; all_servers: boolean; priv_ops?: boolean }

function load(k: string) { try { return localStorage.getItem(k) } catch { return null } }
function save(k: string, v: string | null) { try { v === null ? localStorage.removeItem(k) : localStorage.setItem(k, v) } catch {} }

export const useAuth = defineStore('auth', {
  state: () => ({ token: load('co_token') || '', user: JSON.parse(load('co_user') || 'null') as User | null }),
  getters: {
    isAdmin: (s) => s.user?.role === 'admin',
    canOperate: (s) => s.user?.role === 'admin' || s.user?.role === 'operator',
    canAudit: (s) => s.user?.role === 'admin' || s.user?.role === 'auditor',
    canView: (s) => s.user?.role !== 'auditor',
    // root-level server management (files, processes, services, Docker, firewall)
    canPriv: (s) => s.user?.role === 'admin' || (s.user?.role === 'operator' && !!s.user?.priv_ops),
  },
  actions: {
    set(token: string, user?: User) {
      this.token = token; save('co_token', token)
      if (user) { this.user = user; save('co_user', JSON.stringify(user)) }
    },
    logout() { this.token = ''; this.user = null; save('co_token', null); save('co_user', null) },
  },
})

export const roleNames: Record<string, string> = { admin: '超级管理员', operator: '运维工程师', viewer: '只读观察者', auditor: '审计员' }
export const credKinds: Record<string, string> = {
  ssh_pwd: 'SSH 密码', ssh_key: 'SSH 密钥', rdp: 'RDP 账号', bt_account: '宝塔账号', bt_api_key: '宝塔 API 密钥',
  db: '数据库账号', web: '业务系统账号', other: '其他',
}
export const appTypes: Record<string, string> = { bt_panel: '宝塔面板', web: 'Web 系统', db: '数据库', other: '其他' }

// Platform branding from 系统设置 (readable before login).
export const useSite = defineStore('site', {
  // timezone: the zone scheduled tasks run in (IANA name, '' if the host zone is unnamed)
  state: () => ({ name: 'CloudOps', timezone: '', tzOffset: null as number | null, tzLabel: '' }),
  getters: {
    // true when the browser's current UTC offset differs from the platform zone's
    browserDiffers: (s) => s.tzOffset != null && -new Date().getTimezoneOffset() * 60 !== s.tzOffset,
  },
  actions: {
    async load() {
      try {
        const r = await fetch('/api/public/settings')
        if (r.ok) {
          const d = await r.json()
          if (d.site_name) this.name = d.site_name
          this.timezone = d.timezone || ''; this.tzOffset = d.tz_offset ?? null; this.tzLabel = d.tz_label || ''
        }
      } catch {}
      document.title = this.name
    },
    // fmt shows an instant in the platform zone (matches cron schedules)
    fmt(t: any) { return fmtInZone(t, this.timezone, this.tzOffset) },
  },
})

export const cronTypes: Record<string, string> = { shell: 'Shell 脚本', backup_dir: '备份目录', backup_mysql: '备份 MySQL', url: '访问 URL' }

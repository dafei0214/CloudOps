import { defineStore } from 'pinia'

export interface User { id: number; username: string; display_name: string; role: string; mfa_enabled: boolean; all_servers: boolean }

function load(k: string) { try { return localStorage.getItem(k) } catch { return null } }
function save(k: string, v: string | null) { try { v === null ? localStorage.removeItem(k) : localStorage.setItem(k, v) } catch {} }

export const useAuth = defineStore('auth', {
  state: () => ({ token: load('co_token') || '', user: JSON.parse(load('co_user') || 'null') as User | null }),
  getters: {
    isAdmin: (s) => s.user?.role === 'admin',
    canOperate: (s) => s.user?.role === 'admin' || s.user?.role === 'operator',
    canAudit: (s) => s.user?.role === 'admin' || s.user?.role === 'auditor',
    canView: (s) => s.user?.role !== 'auditor',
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

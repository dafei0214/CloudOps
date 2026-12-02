<template>
  <div class="page">
    <n-tabs v-model:value="tab" type="line" animated>
      <n-tab-pane name="live" :tab="'在线会话' + (live.length ? '（' + live.length + '）' : '')">
        <div class="toolbar"><span class="muted" style="font-size:12px">正在进行的 SSH / RDP / 桌面会话，每 5 秒刷新。SSH 可实时只读监看；管理员可一键阻断，对方会看到中断原因。</span>
          <div class="grow" /><n-button size="small" @click="loadLive">刷新</n-button></div>
        <n-data-table :columns="lCols" :data="live" size="small" :row-key="(r: any) => r.id" />
      </n-tab-pane>
      <n-tab-pane name="sessions" tab="会话记录">
        <div class="toolbar">
          <n-date-picker v-model:value="sf.range" type="daterange" clearable size="small" style="width:250px" />
          <n-select v-model:value="sf.protocol" :options="protoOpts" clearable placeholder="全部协议" size="small" style="width:120px" />
          <n-input v-model:value="sf.user" placeholder="用户名" clearable size="small" style="width:120px" />
          <n-input v-model:value="sf.server" placeholder="服务器" clearable size="small" style="width:130px" />
          <n-input v-model:value="sf.ip" placeholder="来源 IP" clearable size="small" style="width:130px" />
          <n-input v-model:value="sf.cmd" placeholder="执行过的命令，如 rm -rf" clearable size="small" style="width:190px" />
          <n-checkbox v-model:checked="sf.active" size="small">仅进行中</n-checkbox>
          <n-button size="small" type="primary" @click="sp.page = 1; loadSessions()">查询</n-button>
          <div class="grow" />
          <n-button size="small" @click="exportCSV('/api/sessions', sessionQuery())">导出 CSV</n-button>
        </div>
        <n-data-table remote :columns="sCols" :data="sessions" :loading="sLoading" size="small" :pagination="sp" :row-key="(r: any) => r.id"
          @update:page="(p: number) => { sp.page = p; loadSessions() }" @update:page-size="(n: number) => { sp.pageSize = n; sp.page = 1; loadSessions() }" />
      </n-tab-pane>
      <n-tab-pane name="audit" tab="操作日志">
        <div class="toolbar">
          <n-date-picker v-model:value="af.range" type="daterange" clearable size="small" style="width:250px" />
          <n-input v-model:value="af.user" placeholder="用户名" clearable size="small" style="width:120px" />
          <n-select v-model:value="af.action" :options="actionOpts" filterable tag clearable placeholder="动作（前缀）" size="small" style="width:190px" />
          <n-input v-model:value="af.keyword" placeholder="对象或详情关键字" clearable size="small" style="width:170px" />
          <n-input v-model:value="af.ip" placeholder="IP" clearable size="small" style="width:120px" />
          <n-button size="small" type="primary" @click="ap.page = 1; loadAudit()">查询</n-button>
          <div class="grow" />
          <n-button size="small" @click="exportCSV('/api/audit', auditQuery())">导出 CSV</n-button>
        </div>
        <n-data-table remote :columns="aCols" :data="logs" :loading="aLoading" size="small" :pagination="ap" :row-key="(r: any) => r.id"
          @update:page="(p: number) => { ap.page = p; loadAudit() }" @update:page-size="(n: number) => { ap.pageSize = n; ap.page = 1; loadAudit() }" />
      </n-tab-pane>
    </n-tabs>
    <n-modal v-model:show="cmdDlg" preset="card" title="命令记录" style="width:760px">
      <n-data-table :columns="cCols" :data="cmds" size="small" :max-height="460" />
    </n-modal>
  </div>
</template>
<script setup lang="ts">
import { h, onMounted, reactive, ref } from 'vue'
import { NTabs, NTabPane, NDataTable, NSelect, NInput, NButton, NTag, NSpace, NModal, NDatePicker, NCheckbox, useMessage, useDialog } from 'naive-ui'
import { get, post, fmtTime } from '../api/http'
import { usePolling } from '../api/poll'
import { useAuth } from '../store'

const auth = useAuth(), msg = useMessage(), dialog = useDialog()
const tab = ref('live'), live = ref<any[]>([])
async function loadLive() { try { live.value = await get('/api/sessions/live') } catch {} }
usePolling(loadLive, 5000)
function kill(s: any) {
  const reason = ref('')
  dialog.warning({ title: `阻断 ${s.username} → ${s.server_name}`, positiveText: '阻断', negativeText: '取消',
    content: () => h('div', [h('p', { style: 'margin-top:0' }, '会话将立即断开，对方会看到中断原因。'), h(NInput, { value: reason.value, 'onUpdate:value': (v: string) => reason.value = v, placeholder: '中断原因（可选）' })]),
    onPositiveClick: async () => { try { await post(`/api/sessions/${s.id}/kill`, { reason: reason.value }); msg.success('已阻断'); setTimeout(loadLive, 500) } catch (e: any) { msg.error(e.message) } } })
}
const lCols = [
  { title: '#', key: 'id', width: 70 }, { title: '协议', key: 'p', width: 90, render: (r: any) => h(NTag, { size: 'small', bordered: false, type: 'success' }, () => protoName(r.protocol)) },
  { title: '用户', key: 'username', width: 120 }, { title: '服务器', key: 'server_name' }, { title: '来源 IP', key: 'client_ip', width: 140 },
  { title: '开始', key: 's', width: 170, render: (r: any) => fmtTime(r.started_at) },
  { title: '已持续', key: 'd', width: 100, render: (r: any) => { const m = Math.floor((Date.now() - new Date(r.started_at).getTime()) / 60000); return m < 60 ? `${m} 分钟` : `${Math.floor(m / 60)} 小时 ${m % 60} 分` } },
  { title: '监看人数', key: 'watchers', width: 90 },
  { title: '操作', key: 'a', width: 200, render: (r: any) => h(NSpace, { size: 4 }, () => [
    r.watchable ? h(NButton, { size: 'tiny', secondary: true, type: 'primary', onClick: () => window.open('#/watch/' + r.id, '_blank') }, () => '实时监看') : null,
    r.protocol === 'ssh' ? h(NButton, { size: 'tiny', secondary: true, onClick: () => showCmds(r) }, () => '命令') : null,
    auth.isAdmin ? h(NButton, { size: 'tiny', secondary: true, type: 'error', onClick: () => kill(r) }, () => '阻断') : null,
  ]) },
]
const sessions = ref<any[]>([]), logs = ref<any[]>([]), sLoading = ref(false), aLoading = ref(false)
const cmdDlg = ref(false), cmds = ref<any[]>([])
const protoOpts = [['ssh', 'SSH'], ['rdp', 'RDP'], ['rdp-native', '本地 RDP'], ['desktop', '桌面'], ['bt', '宝塔']].map(([value, label]) => ({ label, value }))
const actionOpts = ['login', 'login_fail', 'credential', 'connect', 'exec', 'file', 'firewall', 'process', 'service', 'docker', 'cron', 'probe', 'settings', 'agent_upgrade', 'session_kill', 'session_watch', 'user', 'audit_export']
  .map(v => ({ label: v, value: v }))
const sf = reactive({ range: null as [number, number] | null, protocol: null as string | null, user: '', server: '', ip: '', cmd: '', active: false })
const af = reactive({ range: null as [number, number] | null, user: '', action: null as string | null, keyword: '', ip: '' })
const pager = () => reactive({ page: 1, pageSize: 50, itemCount: 0, showSizePicker: true, pageSizes: [20, 50, 100, 200], prefix: ({ itemCount }: any) => `共 ${itemCount} 条` })
const sp = pager(), ap = pager()

const day = (t: number) => { const d = new Date(t); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}` }
function qs(o: Record<string, any>) {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(o)) if (v !== '' && v !== null && v !== undefined && v !== false) p.set(k, String(v))
  return p
}
const range = (r: [number, number] | null) => r ? { from: day(r[0]), to: day(r[1]) } : {}
const sessionQuery = () => qs({ ...range(sf.range), protocol: sf.protocol, user: sf.user.trim(), server: sf.server.trim(), ip: sf.ip.trim(), cmd: sf.cmd.trim(), active: sf.active ? 1 : '' })
const auditQuery = () => qs({ ...range(af.range), user: af.user.trim(), action: af.action, keyword: af.keyword.trim(), ip: af.ip.trim() })

async function loadSessions() {
  sLoading.value = true
  try {
    const q = sessionQuery(); q.set('page', String(sp.page)); q.set('size', String(sp.pageSize))
    const r = await get('/api/sessions?' + q); sessions.value = r.items; sp.itemCount = r.total
  } catch (e: any) { msg.error(e.message) } finally { sLoading.value = false }
}
async function loadAudit() {
  aLoading.value = true
  try {
    const q = auditQuery(); q.set('page', String(ap.page)); q.set('size', String(ap.pageSize))
    const r = await get('/api/audit?' + q); logs.value = r.items; ap.itemCount = r.total
  } catch (e: any) { msg.error(e.message) } finally { aLoading.value = false }
}
// The API needs the bearer token, so fetch the CSV and hand the browser a blob.
async function exportCSV(path: string, q: URLSearchParams) {
  q.set('format', 'csv')
  const r = await fetch(path + '?' + q, { headers: { Authorization: 'Bearer ' + auth.token } })
  if (!r.ok) { msg.error('导出失败：HTTP ' + r.status); return }
  const name = /filename="([^"]+)"/.exec(r.headers.get('Content-Disposition') || '')?.[1] || 'cloudops.csv'
  const url = URL.createObjectURL(await r.blob())
  const a = document.createElement('a'); a.href = url; a.download = name; document.body.appendChild(a); a.click(); a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 10000)
  msg.success('已导出（最多 50000 条）')
}
onMounted(() => { loadSessions(); loadAudit() })
async function showCmds(s: any) { cmds.value = await get(`/api/sessions/${s.id}/commands`); cmdDlg.value = true }
const dur = (s: any) => { if (!s.ended_at) return '进行中'; const d = (new Date(s.ended_at).getTime() - new Date(s.started_at).getTime()) / 1000; return d < 60 ? `${d.toFixed(0)}秒` : `${(d / 60).toFixed(1)}分` }
const protoName = (p: string) => protoOpts.find(o => o.value === p)?.label || p.toUpperCase()
const sCols = [
  { title: '#', key: 'id', width: 70 }, { title: '协议', key: 'p', width: 90, render: (r: any) => h(NTag, { size: 'small', bordered: false }, () => protoName(r.protocol)) },
  { title: '用户', key: 'username', width: 110 }, { title: '服务器', key: 'server_name' }, { title: '来源 IP', key: 'client_ip', width: 140 },
  { title: '开始', key: 's', width: 170, render: (r: any) => fmtTime(r.started_at) },
  { title: '时长', key: 'd', width: 90, render: (r: any) => r.ended_at ? dur(r) : h(NTag, { size: 'small', bordered: false, type: 'success' }, () => '进行中') },
  { title: '操作', key: 'a', width: 160, render: (r: any) => h(NSpace, { size: 4 }, () => [
    r.protocol === 'ssh' ? h(NButton, { size: 'tiny', secondary: true, onClick: () => showCmds(r) }, () => '命令') : null,
    r.protocol === 'ssh' && r.recording_path && r.ended_at ? h(NButton, { size: 'tiny', secondary: true, type: 'primary', onClick: () => window.open('#/replay/' + r.id, '_blank') }, () => '回放') : null,
  ]) },
]
const aCols = [
  { title: '时间', key: 'ts', width: 170, render: (r: any) => fmtTime(r.ts) }, { title: '用户', key: 'username', width: 110 },
  { title: '动作', key: 'action', width: 170, render: (r: any) => h('span', { class: 'mono', style: /reveal|delete|fail|exec|rotate|kill|firewall|upgrade/.test(r.action) ? 'color:#f0a020' : '' }, r.action) },
  { title: '对象', key: 'target', width: 200, ellipsis: { tooltip: true as const } }, { title: '详情', key: 'detail', ellipsis: { tooltip: true as const } }, { title: 'IP', key: 'ip', width: 130 },
]
const cCols = [
  { title: '时间', key: 'ts', width: 170, render: (r: any) => fmtTime(r.ts) },
  { title: '风险', key: 'risk', width: 80, render: (r: any) => h(NTag, { size: 'small', bordered: false, type: r.risk === 'blocked' ? 'error' : r.risk === 'high' ? 'warning' : 'default' }, () => ({ blocked: '已拦截', high: '高危', normal: '普通' } as any)[r.risk]) },
  { title: '命令', key: 'input', render: (r: any) => h('span', { class: 'mono' }, r.input) },
]
</script>

<template>
  <div class="page">
    <div class="toolbar">
      <n-radio-group v-model:value="typeFilter" size="small">
        <n-radio-button value="">全部</n-radio-button>
        <n-radio-button v-for="(n, k) in cronTypes" :key="k" :value="k">{{ n }}</n-radio-button>
      </n-radio-group>
      <div class="grow" />
      <span class="muted tz">执行时区 {{ site.tzLabel || '-' }}<template v-if="site.browserDiffers"> · 与你的浏览器时区不同，下列时间均按执行时区显示</template></span>
      <n-button size="small" @click="load">刷新</n-button>
      <n-button v-if="auth.isAdmin" type="primary" @click="edit(null)">添加任务</n-button>
    </div>
    <n-data-table :columns="cols" :data="rows" :row-key="(r: any) => r.id" size="small" :scroll-x="1250" :loading="loading" />

    <!-- edit -->
    <n-modal v-model:show="dlg" preset="card" :title="cur.id ? '编辑计划任务' : '添加计划任务'" style="width:720px" :mask-closable="false">
      <n-form label-placement="left" label-width="96">
        <n-form-item label="任务类型">
          <n-radio-group v-model:value="cur.type" :disabled="!!cur.id"><n-radio-button v-for="(n, k) in cronTypes" :key="k" :value="k">{{ n }}</n-radio-button></n-radio-group>
        </n-form-item>
        <n-form-item label="任务名称"><n-input v-model:value="cur.name" :placeholder="namePlaceholder" /></n-form-item>
        <n-form-item label="执行周期">
          <div style="width:100%">
            <n-space size="small" align="center">
              <n-select v-model:value="per.kind" :options="periodOpts" style="width:130px" />
              <template v-if="per.kind === 'week'"><n-select v-model:value="per.week" :options="weekOpts" style="width:90px" /></template>
              <template v-if="per.kind === 'month'"><n-input-number v-model:value="per.day" :min="1" :max="31" style="width:90px" /><span>日</span></template>
              <template v-if="per.kind === 'hour_n'"><span>每</span><n-input-number v-model:value="per.n" :min="1" :max="23" style="width:80px" /><span>小时</span></template>
              <template v-if="per.kind === 'minute_n'"><span>每</span><n-input-number v-model:value="per.n" :min="1" :max="59" style="width:80px" /><span>分钟</span></template>
              <template v-if="['day', 'week', 'month'].includes(per.kind)"><n-input-number v-model:value="per.hour" :min="0" :max="23" style="width:80px" /><span>时</span></template>
              <template v-if="['day', 'week', 'month', 'hour', 'hour_n'].includes(per.kind)"><n-input-number v-model:value="per.minute" :min="0" :max="59" style="width:80px" /><span>分</span></template>
              <n-input v-if="per.kind === 'custom'" v-model:value="per.raw" class="mono" placeholder="分 时 日 月 周，如 30 2 * * *" style="width:240px" />
            </n-space>
            <div class="muted hint">cron：<span class="mono">{{ spec }}</span>（{{ site.tzLabel }}）
              <template v-if="preview.length"> · 接下来：{{ preview.slice(0, 3).map(t => site.fmt(t).slice(5, 16)).join('、') }}</template>
              <span v-if="previewErr" style="color:#d03050"> · {{ previewErr }}</span></div>
          </div>
        </n-form-item>
        <n-form-item :label="serverLabel">
          <div style="width:100%">
            <n-select v-model:value="cur._servers" multiple filterable :options="serverOpts" :placeholder="serverHint" max-tag-count="responsive" />
            <div v-if="cur.type === 'shell'" class="muted hint">Linux 用 /bin/sh 执行，Windows 用 PowerShell 执行，均以 Agent 身份（root / SYSTEM）运行。</div>
          </div>
        </n-form-item>

        <n-form-item v-if="cur.type === 'shell'" label="脚本内容">
          <n-input v-model:value="cur.script" type="textarea" class="mono" :autosize="{ minRows: 6, maxRows: 16 }" placeholder="#!/bin/sh&#10;# 例：清理 7 天前的日志&#10;find /www/wwwlogs -name '*.log' -mtime +7 -delete" />
        </n-form-item>
        <template v-if="cur.type === 'backup_dir'">
          <n-form-item label="备份目录"><n-input v-model:value="cur.src_path" class="mono" placeholder="如 /www/wwwroot/shop 或 D:\Sites\shop" /></n-form-item>
        </template>
        <template v-if="cur.type === 'backup_mysql'">
          <n-form-item label="数据库凭据"><n-select v-model:value="cur.credential_id" :options="dbCredOpts" placeholder="从保险箱选择「数据库账号」" /></n-form-item>
          <n-form-item label="数据库"><n-input v-model:value="cur.db_name" class="mono" placeholder="库名；* 表示全部数据库" style="width:220px" />
            <n-input v-model:value="cur.db_host" class="mono" placeholder="127.0.0.1" style="width:160px;margin-left:8px" />
            <n-input-number v-model:value="cur.db_port" placeholder="3306" :show-button="false" style="width:90px;margin-left:8px" /></n-form-item>
          <div class="muted hint" style="margin:-12px 0 12px 96px">在目标服务器上执行 mysqldump（需已安装 MySQL / MariaDB 客户端），输出为 .sql.gz；密码经环境变量传递，不出现在进程列表中。</div>
        </template>
        <template v-if="cur.type === 'backup_dir' || cur.type === 'backup_mysql'">
          <n-form-item label="保存到"><n-input v-model:value="cur.dest_dir" class="mono" :placeholder="`留空使用默认：${defaults.linux}（Windows：${defaults.win}）`" /></n-form-item>
          <n-form-item label="保留份数"><n-input-number v-model:value="cur.keep" :min="1" :max="365" style="width:120px" /><span class="muted" style="margin-left:8px">超出后自动删除最旧的备份</span></n-form-item>
        </template>
        <n-form-item v-if="cur.type === 'url'" label="URL"><n-input v-model:value="cur.url" class="mono" :placeholder="urlHint" /></n-form-item>

        <n-form-item label="超时"><n-input-number v-model:value="cur.timeout" :min="0" :max="86400" style="width:140px" /><span class="muted" style="margin-left:8px">秒，0 = 默认（脚本 1 小时，备份 2 小时，URL 60 秒）</span></n-form-item>
        <n-form-item label="选项">
          <n-space><n-checkbox v-model:checked="cur.enabled">启用</n-checkbox><n-checkbox v-model:checked="cur.notify_fail">执行失败时发送告警通知</n-checkbox></n-space>
        </n-form-item>
      </n-form>
      <template #footer><div style="text-align:right"><n-button @click="dlg = false">取消</n-button> <n-button type="primary" :loading="saving" @click="save">保存</n-button></div></template>
    </n-modal>

    <!-- run history -->
    <n-drawer v-model:show="hist.show" :width="760" placement="right">
      <n-drawer-content :title="'执行记录：' + hist.name" closable>
        <n-data-table :columns="runCols" :data="hist.runs" size="small" :row-key="(r: any) => r.id" :loading="hist.loading" :max-height="300" />
        <template v-if="hist.run">
          <div class="toolbar" style="margin:14px 0 6px"><b>{{ hist.run.server_name }}</b><span class="muted">{{ site.fmt(hist.run.started_at) }}</span>
            <n-tag size="small" :bordered="false" :type="statusType(hist.run.status)">{{ statusName[hist.run.status] || hist.run.status }}</n-tag>
            <span class="muted mono">exit {{ hist.run.exit_code }}</span></div>
          <pre class="out mono runout">{{ hist.run.output || '（无输出）' }}</pre>
        </template>
      </n-drawer-content>
    </n-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, h, reactive, ref, watch } from 'vue'
import { NDataTable, NButton, NModal, NForm, NFormItem, NInput, NInputNumber, NSelect, NRadioGroup, NRadioButton, NSpace, NCheckbox, NTag, NSwitch,
  NPopconfirm, NDrawer, NDrawerContent, useMessage } from 'naive-ui'
import { get, post, put, del } from '../api/http'
import { usePolling } from '../api/poll'
import { useAuth, useSite, cronTypes } from '../store'

const auth = useAuth(), site = useSite(), msg = useMessage()
const list = ref<any[]>([]), servers = ref<any[]>([]), creds = ref<any[]>([]), loading = ref(false), typeFilter = ref('')
const defaults = reactive({ linux: '/var/backups/cloudops', win: 'C:\\CloudOpsBackup' })

async function load() {
  loading.value = !list.value.length
  try {
    const [t, s] = await Promise.all([get('/api/cron-tasks'), get('/api/servers').catch(() => [])])
    list.value = t; servers.value = s
  } catch (e: any) { msg.error(e.message) } finally { loading.value = false }
}
usePolling(load, 10000)
if (auth.isAdmin) {
  get('/api/credentials').then(r => creds.value = r).catch(() => {})
  get('/api/settings').then(r => { defaults.linux = r.settings.backup_dir_linux; defaults.win = r.settings.backup_dir_windows }).catch(() => {})
}
const rows = computed(() => list.value.filter(t => !typeFilter.value || t.type === typeFilter.value))
const serverOpts = computed(() => servers.value.map(s => ({ label: `${s.name}（${s.os_type === 'windows' ? 'Windows' : 'Linux'}）`, value: s.id })))
const dbCredOpts = computed(() => creds.value.filter(c => c.kind === 'db').map(c => ({ label: `${c.name} · ${c.username}`, value: c.id })))
const serverName = (id: number) => servers.value.find(s => s.id === id)?.name || `#${id}`
const ids = (s: string) => (s || '').split(',').filter(Boolean).map(Number)

// ---- period builder (BT style) ----
const periodOpts = [{ label: '每天', value: 'day' }, { label: '每周', value: 'week' }, { label: '每月', value: 'month' }, { label: '每小时', value: 'hour' },
  { label: '每 N 小时', value: 'hour_n' }, { label: '每 N 分钟', value: 'minute_n' }, { label: '自定义', value: 'custom' }]
const weekNames = ['周日', '周一', '周二', '周三', '周四', '周五', '周六']
const weekOpts = weekNames.map((label, value) => ({ label, value }))
const per = reactive({ kind: 'day', week: 1, day: 1, hour: 2, minute: 30, n: 1, raw: '' })
const spec = computed(() => {
  const m = per.minute ?? 0, hh = per.hour ?? 0
  switch (per.kind) {
    case 'day': return `${m} ${hh} * * *`
    case 'week': return `${m} ${hh} * * ${per.week}`
    case 'month': return `${m} ${hh} ${per.day} * *`
    case 'hour': return `${m} * * * *`
    case 'hour_n': return `${m} */${per.n} * * *`
    case 'minute_n': return `*/${per.n} * * * *`
  }
  return per.raw.trim()
})
function parseSpec(s: string) {
  const f = s.trim().split(/\s+/), n = (x: string) => /^\d+$/.test(x)
  Object.assign(per, { kind: 'custom', raw: s })
  if (f.length !== 5) return
  const [mi, ho, dom, mon, dow] = f
  if (mon !== '*') return
  if (n(mi) && n(ho) && dom === '*' && dow === '*') Object.assign(per, { kind: 'day', minute: +mi, hour: +ho })
  else if (n(mi) && n(ho) && dom === '*' && /^[0-6]$/.test(dow)) Object.assign(per, { kind: 'week', minute: +mi, hour: +ho, week: +dow })
  else if (n(mi) && n(ho) && n(dom) && dow === '*') Object.assign(per, { kind: 'month', minute: +mi, hour: +ho, day: +dom })
  else if (n(mi) && ho === '*' && dom === '*' && dow === '*') Object.assign(per, { kind: 'hour', minute: +mi })
  else if (n(mi) && /^\*\/\d+$/.test(ho) && dom === '*' && dow === '*') Object.assign(per, { kind: 'hour_n', minute: +mi, n: +ho.slice(2) })
  else if (/^\*\/\d+$/.test(mi) && ho === '*' && dom === '*' && dow === '*') Object.assign(per, { kind: 'minute_n', n: +mi.slice(2) })
}
function describe(s: string) {
  const f = s.trim().split(/\s+/), p2 = (x: string) => x.padStart(2, '0')
  if (s.startsWith('@')) return ({ '@daily': '每天 00:00', '@hourly': '每小时', '@weekly': '每周日 00:00', '@monthly': '每月 1 日 00:00' } as any)[s] || s.replace('@every', '每隔')
  if (f.length !== 5) return s
  const [mi, ho, dom, mon, dow] = f, n = (x: string) => /^\d+$/.test(x)
  if (mon === '*' && n(mi) && n(ho) && dom === '*' && dow === '*') return `每天 ${p2(ho)}:${p2(mi)}`
  if (mon === '*' && n(mi) && n(ho) && dom === '*' && /^[0-6]$/.test(dow)) return `每${weekNames[+dow]} ${p2(ho)}:${p2(mi)}`
  if (mon === '*' && n(mi) && n(ho) && n(dom) && dow === '*') return `每月 ${dom} 日 ${p2(ho)}:${p2(mi)}`
  if (mon === '*' && n(mi) && ho === '*' && dom === '*' && dow === '*') return `每小时第 ${mi} 分`
  if (mon === '*' && n(mi) && /^\*\/\d+$/.test(ho) && dom === '*' && dow === '*') return `每 ${ho.slice(2)} 小时（第 ${mi} 分）`
  if (mon === '*' && /^\*\/\d+$/.test(mi) && ho === '*' && dom === '*' && dow === '*') return `每 ${mi.slice(2)} 分钟`
  return s
}
const preview = ref<string[]>([]), previewErr = ref('')
let pvTimer: any = null
watch(spec, v => {
  clearTimeout(pvTimer)
  pvTimer = setTimeout(async () => {
    if (!dlg.value || !v) return
    try { preview.value = (await post('/api/cron/preview', { spec: v })).next; previewErr.value = '' } catch (e: any) { preview.value = []; previewErr.value = e.message }
  }, 300)
})

// ---- edit ----
const dlg = ref(false), saving = ref(false), cur = ref<any>({})
const urlHint = 'https://example.com/cron.php' // bound: a literal "://" in a static attribute trips vue-tsc here
const serverLabel = computed(() => cur.value.type === 'url' ? '发起位置' : '目标服务器')
const serverHint = computed(() => cur.value.type === 'url' ? '不选 = 由平台直接访问' : '选择执行的服务器')
const namePlaceholder = computed(() => ({ shell: '如：清理过期日志', backup_dir: '如：备份网站目录', backup_mysql: '如：每日备份订单库', url: '如：定时触发 cron.php' } as any)[cur.value.type])
function edit(t: any) {
  cur.value = t ? { ...t, _servers: ids(t.server_ids) } : { type: 'shell', name: '', enabled: true, notify_fail: true, keep: 7, timeout: 0, db_name: '*', db_host: '127.0.0.1', db_port: 3306, _servers: [] }
  if (t) parseSpec(t.spec); else Object.assign(per, { kind: 'day', hour: 2, minute: 30 })
  preview.value = []; previewErr.value = ''
  dlg.value = true
  setTimeout(() => { const v = spec.value; post('/api/cron/preview', { spec: v }).then(r => preview.value = r.next).catch(() => {}) }, 50)
}
async function save() {
  saving.value = true
  const body = { ...cur.value, spec: spec.value, server_ids: (cur.value._servers || []).join(',') }
  delete body._servers; delete body.next_run_at; delete body.running
  try {
    body.id ? await put('/api/cron-tasks/' + body.id, body) : await post('/api/cron-tasks', body)
    msg.success('已保存'); dlg.value = false; load()
  } catch (e: any) { msg.error(e.message) } finally { saving.value = false }
}
async function toggle(t: any, v: boolean) { try { await put(`/api/cron-tasks/${t.id}/enabled`, { enabled: v }); load() } catch (e: any) { msg.error(e.message) } }
async function run(t: any) { try { await post(`/api/cron-tasks/${t.id}/run`); msg.success('已开始执行，可在「日志」查看结果'); setTimeout(load, 1500) } catch (e: any) { msg.error(e.message) } }
async function remove(t: any) { try { await del('/api/cron-tasks/' + t.id); load() } catch (e: any) { msg.error(e.message) } }

// ---- history ----
const hist = reactive({ show: false, id: 0, name: '', runs: [] as Record<string, unknown>[], run: null as Record<string, any> | null, loading: false })
async function openHist(t: any) { Object.assign(hist, { show: true, id: t.id, name: t.name, runs: [], run: null }); loadHist() }
async function loadHist() {
  hist.loading = true
  try { hist.runs = await get(`/api/cron-tasks/${hist.id}/runs?limit=100`); if (hist.runs[0]) showRun(hist.runs[0]) } catch (e: any) { msg.error(e.message) } finally { hist.loading = false }
}
async function showRun(r: any) { try { hist.run = await get('/api/cron-runs/' + r.id) } catch (e: any) { msg.error(e.message) } }
const statusName: Record<string, string> = { success: '成功', failed: '失败', partial: '部分失败', running: '执行中' }
const statusType = (s: string) => ({ success: 'success', failed: 'error', partial: 'warning', running: 'info' } as any)[s] || 'default'
const dur = (r: any) => r.ended_at ? Math.max(0, Math.round((new Date(r.ended_at).getTime() - new Date(r.started_at).getTime()) / 1000)) + ' 秒' : '-'
const runCols = [
  { title: '开始时间', key: 'started_at', width: 165, render: (r: any) => h('a', { class: 'nowrap', style: 'cursor:pointer', onClick: () => showRun(r) }, site.fmt(r.started_at)) },
  { title: '服务器', key: 'server_name', ellipsis: { tooltip: true as const } },
  { title: '触发', key: 'trigger', width: 70, render: (r: any) => r.trigger === 'manual' ? '手动' : '定时' },
  { title: '耗时', key: 'd', width: 80, render: dur },
  { title: '结果', key: 'status', width: 90, render: (r: any) => h(NTag, { size: 'small', bordered: false, type: statusType(r.status) }, () => statusName[r.status] || r.status) },
]

const target = (t: any) => {
  const list = ids(t.server_ids)
  if (!list.length) return t.type === 'url' ? '平台' : '-'
  return list.length <= 2 ? list.map(serverName).join('、') : `${serverName(list[0])} 等 ${list.length} 台`
}
const detail = (t: any) => ({ shell: (t.script || '').split('\n').find((l: string) => l.trim() && !l.startsWith('#')) || '', backup_dir: t.src_path,
  backup_mysql: `${t.db_name === '*' ? '全部数据库' : t.db_name} @ ${t.db_host}:${t.db_port}`, url: t.url } as any)[t.type]
const cols = [
  { title: '任务', key: 'name', width: 210, fixed: 'left' as const, render: (r: any) => h('div', [h('b', r.name), h('div', { class: 'muted mono', style: 'font-size:11px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:190px' }, detail(r))]) },
  { title: '类型', key: 'type', width: 100, render: (r: any) => h(NTag, { size: 'small', bordered: false }, () => cronTypes[r.type] || r.type) },
  { title: '执行周期', key: 'spec', width: 160, render: (r: any) => h('div', [describe(r.spec), h('div', { class: 'muted mono', style: 'font-size:11px' }, r.spec)]) },
  { title: '目标', key: 'target', width: 170, ellipsis: { tooltip: true as const }, render: target },
  { title: '上次执行', key: 'last', width: 190, render: (r: any) => r.running ? h(NTag, { size: 'small', bordered: false, type: 'info' }, () => '执行中…')
      : r.last_run_at ? h('span', { class: 'nowrap' }, [site.fmt(r.last_run_at).slice(5, 16) + ' ', h(NTag, { size: 'small', bordered: false, type: statusType(r.last_status) }, () => statusName[r.last_status] || r.last_status || '-')]) : h('span', { class: 'muted' }, '未执行') },
  { title: '下次执行', key: 'next', width: 120, render: (r: any) => r.enabled && r.next_run_at ? h('span', { class: 'nowrap' }, site.fmt(r.next_run_at).slice(5, 16)) : h('span', { class: 'muted' }, '-') },
  { title: '启用', key: 'enabled', width: 70, render: (r: any) => h(NSwitch, { size: 'small', value: r.enabled, disabled: !auth.isAdmin, 'onUpdate:value': (v: boolean) => toggle(r, v) }) },
  { title: '操作', key: 'act', width: 230, render: (r: any) => h(NSpace, { size: 2 }, () => [
    auth.isAdmin ? h(NButton, { size: 'tiny', quaternary: true, type: 'primary', disabled: r.running, onClick: () => run(r) }, () => '执行') : null,
    h(NButton, { size: 'tiny', quaternary: true, onClick: () => openHist(r) }, () => '日志'),
    auth.isAdmin ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => edit(r) }, () => '编辑') : null,
    auth.isAdmin ? h(NPopconfirm, { onPositiveClick: () => remove(r) }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, () => '删除'), default: () => `删除任务「${r.name}」及其执行记录？已生成的备份文件不会删除。` }) : null,
  ]) },
]
</script>

<style scoped>
.hint { font-size: 12px; margin-top: 4px; }
.tz { font-size: 12px; }
.runout { max-height: 46vh; font-size: 12px; }
</style>
